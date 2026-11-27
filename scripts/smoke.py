#!/usr/bin/env python3
"""Exercise real HTTP, durable batches, experiment reconciliation and tenant isolation."""
import json
import os
import time
import urllib.request
import urllib.error
import uuid

BASE = os.getenv('SOCPOOL_BASE_URL', 'http://localhost:8080')
TOKEN = os.environ['SOCPOOL_TOKEN_A']

def call(path, body=None, token=TOKEN, headers=None, method=None):
    data = None if body is None else (body if isinstance(body, bytes) else json.dumps(body).encode())
    h = {'Authorization': 'Bearer ' + token, 'Content-Type': 'application/json', **(headers or {})}
    req = urllib.request.Request(BASE + path, data=data, headers=h, method=method)
    with urllib.request.urlopen(req, timeout=60) as res:
        raw = res.read()
        return res.status, dict(res.headers), json.loads(raw) if res.headers.get_content_type() == 'application/json' else raw

def main():
    assert call('/readyz')[0] == 200
    exp = call('/api/v1/experiments', {'name': 'Smoke · ' + str(uuid.uuid4())[:8]})[2]
    run = call('/api/v1/experiments/' + exp['id'] + '/runs', {'mode': 'throughput', 'manifest': {'fixture': 'smoke-v1'}})[2]
    labels = {'X-Run-ID': run['id']}
    body = {'model': 'mock-chat', 'messages': [{'role': 'user', 'content': '2+2?'}]}
    status, headers, result = call('/v1/chat/completions', body, headers=labels)
    assert status == 200 and result['choices'][0]['message']['content'] == '4'
    request_id = headers.get('X-Request-Id') or headers.get('X-Request-ID')
    assert request_id
    detail = call('/api/v1/requests/' + request_id)[2]
    assert detail['status'] == 'succeeded'
    attempts = call('/api/v1/requests/' + request_id + '/attempts')[2]['data']
    assert len(attempts) == 1 and attempts[0]['duration_ms'] >= 90
    stream = call('/v1/chat/completions', {**body, 'stream': True}, headers=labels)[2]
    assert b'[DONE]' in stream and b'usage' in stream
    assert call('/v1/responses', {'model': 'mock-chat', 'input': '2+2?', 'store': False}, headers=labels)[0] == 200
    assert call('/v1/embeddings', {'model': 'mock-embedding', 'input': 'shared inference'}, headers=labels)[0] == 200
    lines = b''.join(json.dumps({'custom_id': str(i), 'endpoint': '/v1/chat/completions', 'body': body}).encode() + b'\n' for i in range(2))
    batch_headers = {**labels, 'Idempotency-Key': str(uuid.uuid4()), 'Content-Type': 'application/x-ndjson'}
    batch = call('/api/v1/batches', lines, headers=batch_headers)[2]
    duplicate = call('/api/v1/batches', lines, headers=batch_headers)[2]
    assert duplicate['id'] == batch['id'] and duplicate['duplicate']
    deadline = time.monotonic() + 20
    while time.monotonic() < deadline:
        b = call('/api/v1/batches/' + batch['id'])[2]
        if b['status'] == 'completed': break
        time.sleep(.1)
    else: raise AssertionError('batch did not finish: ' + str(b))
    results = call('/api/v1/batches/' + batch['id'] + '/results')[2]
    assert len(results['data']) == 2
    call('/api/v1/runs/' + run['id'] + '/finish', {'wall_ms': 3000, 'samples': 6, 'status': 'completed'})
    stats = call('/api/v1/runs/' + run['id'] + '/stats')[2]
    assert stats['counts']['logical_calls'] == stats['counts']['attempt_starts'] == stats['counts']['succeeded'] == 6, stats
    export = call('/api/v1/experiments/' + exp['id'] + '/export')[2]
    manifest_line, records = export.split(b'\n', 1)
    import hashlib
    manifest = json.loads(manifest_line)
    assert hashlib.sha256(records).hexdigest() == manifest['content_sha256']
    try:
        call('/api/v1/requests/' + request_id, token=os.environ['SOCPOOL_TOKEN_B'])
        raise AssertionError('cross-tenant read succeeded')
    except urllib.error.HTTPError as e:
        assert e.code == 404
    print(json.dumps({'passed': True, 'run_id': run['id'], 'logical_calls': 6, 'attempts': 6,
                      'checks': ['JSON', 'SSE', 'Responses', 'Embeddings', 'batch idempotency', 'stats', 'export checksum', 'tenant isolation']}, indent=2))

if __name__ == '__main__': main()
