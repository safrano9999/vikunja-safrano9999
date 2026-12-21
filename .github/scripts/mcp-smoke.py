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


def request(path, body=None, token=None, method=None, content_type="application/json", markdown=False):
    headers = {'Accept': 'application/json, text/event-stream'}
    data = None
    if body is not None:
        data = json.dumps(body).encode()
        headers['Content-Type'] = content_type
    if markdown:
        headers['X-Vikunja-Format'] = 'markdown'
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


def check_vmap_requests(token, task_id, attachment_id):
    path = f'/tasks/{task_id}'
    task = request(path + '?format=markdown&expand=subtasks&expand=buckets&expand=reactions&expand=comment_count', token=token)
    assert task['id'] == task_id and 'After' in task['description']
    new_description = task['description'] + '\n\nVMAP saved this note.'
    request(path, [
        {'op': 'test', 'path': '/description', 'value': task['description']},
        {'op': 'replace', 'path': '/description', 'value': new_description},
    ], token, 'PATCH', 'application/json-patch+json', markdown=True)
    assert 'VMAP saved this note.' in request(path + '?format=markdown', token=token)['description']
    for done in (True, False):
        assert request(path, {'done': done}, token, 'PATCH', 'application/merge-patch+json')['done'] is done
    request(path + '/comments', {'comment': 'Check: VMAP smoke test'}, token, markdown=True)
    comments = request(path + '/comments?format=markdown', token=token)
    assert any('Check: VMAP smoke test' in item['comment'] for item in comments['items'])
    assert any(item['id'] == attachment_id for item in request(path + '/attachments', token=token)['items'])
    download = urllib.request.Request(BASE + path + f'/attachments/{attachment_id}', headers={'Authorization': 'Bearer ' + token})
    with urllib.request.urlopen(download, timeout=30) as response:
        assert response.read() == b'CI attachment'
    info = request('/info', token=token)
    if 'time_tracking' in (info.get('enabled_pro_features') or []):
        assert 'items' in request(path + '/time-entries', token=token)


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
    preview = tool(token, 'powermove_scalpel', {'task': task['id'], 'find': 'Before', 'replace': 'After', 'dry_run': True})
    assert preview['replacements'] == 1
    assert 'Before' in tool(token, 'tasks_read', {'task': task['id']})['description']
    tool(token, 'powermove_scalpel', {'task': task['id'], 'find': 'Before', 'replace': 'After'})
    tool(token, 'powermove_scalpel', {'task': task['id'], 'find': 'Before', 'replace': 'After'}, error=True)
    attachment = tool(token, 'powermove_vault', {
        'action': 'upload', 'task': task['id'], 'file_name': 'ci.txt',
        'mime_type': 'text/plain', 'base64': base64.b64encode(b'CI attachment').decode(),
    })
    listed = tool(token, 'tasks_list', {'filter': f"project_id = {project['id']}", 'per_page': 50})
    assert listed['returned_count'] == 1 and listed['next_arguments'] is None
    assert 'description' not in listed['items'][0]
    catalog = tool(token, 'find_action', {})['actions']
    for name in ['powermove_lists', 'powermove_scalpel', 'powermove_vault']:
        assert any(entry['name'] == name for entry in catalog)
    assert not any(entry['name'] in {'powermove', 'powermove_hooks', 'powermove_follow', 'powermove_watchvikunja_scan'} for entry in catalog)
    action(token, 'powermove', {'action': 'start'}, error=True)
    tool(token, 'tasks_update', {'task': task['id'], 'title': 'Explicit change persists'})
    check_vmap_requests(token, task['id'], attachment['id'])
    review = tool(token, 'powermove_lists', {
        'action': 'create', 'name': f"Upgrade review {task['id']}", 'selection': {'project_id': project['id']},
    })
    cursor = action(token, 'powermove_lists', {
        'action': 'set', 'id': review['id'], 'version': review['version'], 'task_id': task['id'],
    })
    assert cursor['task']['id'] == task['id']
    fd = os.open(STATE, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, 'w') as state:
        json.dump({'token': token, 'task': task['id'], 'attachment': attachment['id'], 'review': review['id'], 'version': cursor['powermove']['version']}, state)
    print('Task links, share lifecycle and selected Powermove features verified')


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
    cursor = tool(token, 'powermove_lists', {'action': 'cursor', 'id': state['review']})
    assert cursor['task']['id'] == state['task']
    assert cursor['powermove']['version'] == state['version']
    members = tool(token, 'powermove_lists', {'action': 'members', 'id': state['review']})
    assert members['items'] == [state['task']]
    assert 'VMAP saved this note.' in task['description']
    comments = request(f"/tasks/{state['task']}/comments?format=markdown", token=token)
    assert any('Check: VMAP smoke test' in item['comment'] for item in comments['items'])
    STATE.unlink()
    print('Restart preserved tasks and attachments; old tool remains absent')



if sys.argv[1] == 'setup':
    setup()
else:
    resume()
