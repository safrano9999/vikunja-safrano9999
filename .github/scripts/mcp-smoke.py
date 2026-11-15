"""Run only on the GitHub runner against its disposable PostgreSQL-backed app."""
import base64
import datetime
import json
import os
import pathlib
import sys
import urllib.request

BASE = 'http://127.0.0.1:18080/api/v2'
STATE = pathlib.Path('/tmp/vikunja-smoke-state.json')


def request(path, body=None, token=None, method=None):
    headers = {'Accept': 'application/json, text/event-stream'}
    data = None
    if body is not None:
        data = json.dumps(body).encode()
        headers['Content-Type'] = 'application/json'
    if token:
        headers['Authorization'] = 'Bearer ' + token
    req = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=30) as response:
        text = response.read().decode()
    if not text:
        return None
    if text.startswith('event:') or '\ndata:' in text:
        text = next(line[5:].strip() for line in text.splitlines() if line.startswith('data:'))
    return json.loads(text)


def tool(token, name, arguments, error=False):
    message = request('/mcp', {
        'jsonrpc': '2.0', 'id': 1, 'method': 'tools/call',
        'params': {'name': name, 'arguments': arguments},
    }, token)
    assert 'error' not in message, 'MCP protocol error'
    result = message['result']
    if error:
        assert result.get('isError'), 'Expected rejected call'
        return None
    assert not result.get('isError'), 'MCP tool failed: ' + name
    return json.loads(result['content'][0]['text'])


def action(token, name, arguments, error=False):
    return tool(token, 'do_action', {'action': name, 'arguments': arguments}, error)


def setup():
    jwt = request('/login', {'username': 'ci-reviewer', 'password': os.environ['CI_USER_PASSWORD']})['token']
    expires = (datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(hours=2)).isoformat()
    routes = request('/routes', token=jwt)
    permissions = {group: list(actions) for group, actions in routes.items() if not group.startswith('$')}
    token = request('/tokens', {
        'title': 'disposable smoke test', 'expires_at': expires,
        'permissions': permissions,
    }, jwt)['token']
    project = tool(token, 'projects_create', {'title': 'Disposable test project'})
    task = tool(token, 'tasks_create', {'project': project['id'], 'title': 'Check explicit mutation', 'description': '<p>Before edit</p>'})
    bases = [{'label': 'public', 'url': 'https://example.invalid/vikunja/'},
             {'label': 'vpn', 'url': 'http://100.64.0.1:3456/'}]
    linked = tool(token, 'tasks_read', {'task': task['id'], 'web_ui_bases': bases})
    assert linked['web_links']['urls'][0]['url'] == f"https://example.invalid/vikunja/tasks/{task['id']}"
    assert linked['web_links']['urls'][1]['url'] == f"http://100.64.0.1:3456/tasks/{task['id']}"
    share = action(token, 'shares_create', {
        'project': project['id'], 'permission': 0, 'password': 'ci-share-password', 'web_ui_bases': bases,
    })
    assert not share.get('password')
    assert share['web_links']['kind'] == 'project_share'
    action(token, 'shares_delete', {'project': project['id'], 'share': share['id']})
    action(token, 'shares_read', {'project': project['id'], 'share': share['id']}, error=True)
    assert linked['link'] == f"/tasks/{task['id']}"
    events = tool(token, 'powermove_hooks', {'action': 'events'})
    assert 'task.updated' in events
    hook = tool(token, 'powermove_hooks', {
        'action': 'create', 'project_id': project['id'],
        'target_url': 'https://example.invalid/hooks', 'events': ['task.updated'], 'secret': 'ci-signing-secret',
    })
    assert not hook.get('secret')
    updated = tool(token, 'powermove_hooks', {
        'action': 'update', 'project_id': project['id'], 'webhook_id': hook['id'],
        'target_url': 'https://example.invalid/next', 'secret': 'ci-rotated-secret',
    })
    assert updated['target_url'].endswith('/next') and not updated.get('secret')
    tool(token, 'powermove_hooks', {'action': 'delete', 'project_id': project['id'], 'webhook_id': hook['id']})
    preview = tool(token, 'powermove_scalpel', {'task': task['id'], 'find': 'Before', 'replace': 'After', 'dry_run': True})
    assert preview['replacements'] == 1
    assert 'Before' in tool(token, 'tasks_read', {'task': task['id']})['description']
    tool(token, 'powermove_scalpel', {'task': task['id'], 'find': 'Before', 'replace': 'After'})
    tool(token, 'powermove_scalpel', {'task': task['id'], 'find': 'Before', 'replace': 'After'}, error=True)
    attachment = tool(token, 'powermove_vault', {
        'action': 'upload', 'task': task['id'], 'file_name': 'ci.txt',
        'mime_type': 'text/plain', 'base64': base64.b64encode(b'CI attachment').decode(),
    })
    tool(token, 'powermove_follow', {'action': 'delete', 'entity': 'task', 'entity_id': task['id']})
    tool(token, 'powermove_follow', {'action': 'create', 'entity': 'task', 'entity_id': task['id']})
    listed = tool(token, 'tasks_list', {'filter': f"project_id = {project['id']}", 'per_page': 50})
    assert listed['returned_count'] == 1 and listed['next_arguments'] is None
    assert 'description' not in listed['items'][0]
    catalog = tool(token, 'find_action', {})['actions']
    for name in ['powermove_hooks', 'powermove_scalpel', 'powermove_vault', 'powermove_follow']:
        assert any(entry['name'] == name for entry in catalog)
    assert not any(entry['name'] == 'powermove' for entry in catalog)
    action(token, 'powermove', {'action': 'start'}, error=True)
    tool(token, 'tasks_update', {'task': task['id'], 'title': 'Explicit change persists'})
    fd = os.open(STATE, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, 'w') as state:
        json.dump({'token': token, 'task': task['id'], 'attachment': attachment['id']}, state)
    print('Task links, share lifecycle and all six Powermove features verified')


def resume():
    state = json.loads(STATE.read_text())
    token = state['token']
    task = tool(token, 'tasks_read', {'task': state['task']})
    assert task['title'] == 'Explicit change persists'
    assert 'After' in task['description']
    attachment = tool(token, 'powermove_vault', {
        'action': 'download', 'task': state['task'], 'attachment_id': state['attachment'],
    })
    assert base64.b64decode(attachment['base64']) == b'CI attachment'
    assert attachment['next_offset'] is None
    action(token, 'powermove', {}, error=True)
    STATE.unlink()
    print('Restart preserved tasks and attachments; old tool remains absent')



if sys.argv[1] == 'setup':
    setup()
else:
    resume()
