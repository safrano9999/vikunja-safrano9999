"""Run only on the GitHub runner against its disposable PostgreSQL-backed app."""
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


def setup(mode):
    jwt = request('/login', {'username': 'ci-reviewer', 'password': os.environ['CI_USER_PASSWORD']})['token']
    expires = (datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(hours=2)).isoformat()
    token = request('/tokens', {
        'title': 'disposable smoke test', 'expires_at': expires,
        'permissions': {
            'mcp': ['access'], 'tasks': ['read_one', 'read_all', 'create', 'update'],
            'projects': ['read_one', 'read_all', 'create'],
            'projects_shares': ['read_one', 'read_all', 'create', 'delete'],
        },
    }, jwt)['token']
    project = tool(token, 'projects_create', {'title': 'Disposable test project'})
    task = tool(token, 'tasks_create', {'project': project['id'], 'title': 'Check explicit mutation'})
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
    run = tool(token, 'powermove', {
        'action': 'start', 'scope': 'one disposable task', 'task_ids': [task['id']],
        'checkpoint': {'rule_version': 1, 'rules': 'wait for Go', 'approvals': 'read only', 'outcome': ''},
    })['run']
    assert run['ephemeral'] == (mode == '1')
    tool(token, 'tasks_update', {'task': task['id'], 'title': 'Explicit change persists'})
    tool(token, 'powermove', {'action': 'advance', 'id': run['id'], 'revision': 1}, error=True)
    fd = os.open(STATE, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, 'w') as state:
        json.dump({'token': token, 'task': task['id'], 'run': run['id'], 'mode': mode}, state)
    print(f'Mode {mode}: task links, share lifecycle and Powermove verified')


def resume():
    state = json.loads(STATE.read_text())
    token = state['token']
    task = tool(token, 'tasks_read', {'task': state['task']})
    assert task['title'] == 'Explicit change persists'
    tool(token, 'powermove', {'action': 'read', 'id': state['run']}, error=state['mode'] == '1')
    if state['mode'] == '0':
        tool(token, 'powermove', {'action': 'end', 'id': state['run'], 'revision': 1})
    STATE.unlink()
    print(f"Mode {state['mode']}: restart semantics and ordinary task persistence verified")


if sys.argv[1] == 'setup':
    setup(sys.argv[2])
else:
    resume()
