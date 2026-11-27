#!/usr/bin/env python3
"""SIGKILL a dedicated gateway after network start; restart without replaying unknown work."""
import json, os, signal, socket, subprocess, time, urllib.request, uuid
from pathlib import Path

def port():
    with socket.socket() as s:s.bind(('127.0.0.1',0));return s.getsockname()[1]
name='socpool_crash_'+uuid.uuid4().hex;gp,mp=port(),port();base='http://127.0.0.1:'+str(gp)
env={**os.environ,'DATABASE_URL':f'postgres:///{name}?host=/tmp'}
config=Path('.local')/(name+'.yaml');config.write_text(Path('configs/mock.yaml').read_text().replace('127.0.0.1:8080','127.0.0.1:'+str(gp)).replace('127.0.0.1:8091','127.0.0.1:'+str(mp)))
log=open('.local/'+name+'.log','w');gateway=mock=None
def call(path,body=None,method=None):
    req=urllib.request.Request(base+path,data=None if body is None else body if isinstance(body,bytes) else json.dumps(body).encode(),method=method,headers={'Authorization':'Bearer '+env['SOCPOOL_TOKEN_A'],'Content-Type':'application/json','Idempotency-Key':'crash-fixture'})
    with urllib.request.urlopen(req,timeout=10) as res:return json.load(res)
def wait_ready(url):
    until=time.monotonic()+15
    while time.monotonic()<until:
        try:
            with urllib.request.urlopen(url,timeout=1) as r:
                if r.status==200:return
        except Exception:pass
        time.sleep(.05)
    raise AssertionError('process not ready')
def control(delay):
    body={'header_delay':delay,'chunk_count':4,'usage_present':True,'error_at':-1}
    with urllib.request.urlopen(urllib.request.Request(f'http://127.0.0.1:{mp}/__control',data=json.dumps(body).encode(),method='PUT',headers={'Content-Type':'application/json'})) as r:assert r.status==204
def start():
    p=subprocess.Popen(['bin/gateway','-config',str(config)],env=env,stdout=log,stderr=log);wait_ready(base+'/readyz');return p
try:
    subprocess.run(['createdb',name],check=True)
    subprocess.run(['bin/gateway','-config',str(config),'-migrate'],env=env,stdout=log,stderr=log,check=True)
    mock=subprocess.Popen(['bin/mock','-listen','127.0.0.1:'+str(mp),'-truth','.local/'+name+'-truth.jsonl'],env=env,stdout=log,stderr=log);wait_ready(f'http://127.0.0.1:{mp}/livez');control(2000)
    gateway=start()
    items=[{'custom_id':str(i),'endpoint':'/v1/chat/completions','body':{'model':'mock-chat','messages':[{'role':'user','content':'crash fixture'}]}} for i in range(5)]
    batch=call('/api/v1/batches',b''.join(json.dumps(x).encode()+b'\n' for x in items))
    deadline=time.monotonic()+10;sent=[]
    while time.monotonic()<deadline:
        rows=call('/api/v1/requests')['data']
        sent=[r for r in rows if r['status']=='sending' and call('/api/v1/requests/'+r['request_id']+'/attempts')['data'][0].get('start_at')]
        if sent:break
        time.sleep(.01)
    assert sent,'No confirmed attempt start'
    gateway.kill();gateway.wait(timeout=5);control(100);gateway=start()
    deadline=time.monotonic()+10
    while time.monotonic()<deadline:
        state=call('/api/v1/batches/'+batch['id'])
        if state['status']=='completed_with_errors':break
        time.sleep(.1)
    else:raise AssertionError(state)
    for request in sent:
        rid=request['request_id'];assert call('/api/v1/requests/'+rid)['status']=='unknown'
        assert len(call('/api/v1/requests/'+rid+'/attempts')['data'])==1
    rows=call('/api/v1/requests')['data'];assert len(rows)==5
    assert sum(len(call('/api/v1/requests/'+r['request_id']+'/attempts')['data']) for r in rows)==5
    result={'passed':True,'method':'actual SIGKILL after confirmed network start, then process restart','accepted':5,'unknown':len(sent),'counts':state['counts'],'attempts':5}
    Path('artifacts/crash-recovery.json').write_text(json.dumps(result,indent=2)+'\n');print(json.dumps(result,indent=2))
finally:
    for process in (gateway,mock):
        if process and process.poll() is None:
            process.terminate()
            try:process.wait(timeout=22)
            except subprocess.TimeoutExpired:process.kill();process.wait()
    log.close();subprocess.run(['dropdb','--if-exists',name],check=False);config.unlink(missing_ok=True)
