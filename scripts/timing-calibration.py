#!/usr/bin/env python3
"""Predeclared 20 ms absolute tolerance for a 200 ms same-host HTTP fixture."""
import json, os, statistics, time, urllib.request
from pathlib import Path
from smoke import call

MOCK=os.getenv('SOCPOOL_MOCK_URL','http://localhost:8091')
def control(fixture):
    with urllib.request.urlopen(urllib.request.Request(MOCK+'/__control',data=json.dumps(fixture).encode(),method='PUT',headers={'Content-Type':'application/json'})) as res: assert res.status==204
def percentile(xs,p):
    ys=sorted(xs);rank=(len(xs)-1)*p;lo=int(rank);hi=min(lo+1,len(xs)-1);return ys[lo]+(ys[hi]-ys[lo])*(rank-lo)
original=json.load(urllib.request.urlopen(MOCK+'/__control'))
fixture={**original,'header_delay':200,'enforce_limits':False,'status':0,'error_at':-1}
body={'model':'mock-chat','messages':[{'role':'user','content':'calibration'}]}
report={'fixture':fixture,'direct_samples':100,'gateway_samples':20,'absolute_tolerance_ms':20,'tolerance_basis':'200 ms injected delay; 20 ms allowance declared before sampling for OS scheduling, HTTP and monotonic timer overhead; this is not GPU timing','load_start':os.getloadavg()}
try:
    control(fixture);direct=[];observed=[]
    for i in range(100):
        request=urllib.request.Request(MOCK+'/v1/chat/completions',data=json.dumps(body).encode(),headers={'Authorization':'Bearer '+os.environ['MOCK_UPSTREAM_KEY_'+'ABCD'[i%4]],'Content-Type':'application/json'})
        start=time.monotonic_ns()
        with urllib.request.urlopen(request,timeout=10) as response: response.read()
        direct.append((time.monotonic_ns()-start)/1e6)
    for i in range(20):
        _,headers,_=call('/v1/chat/completions',body)
        rid=next(v for k,v in headers.items() if k.lower()=='x-request-id')
        detail=call('/api/v1/requests/'+rid)[2]
        observed.append(detail['timing']['upstream_latency_ms'])
    for name,values in [('direct_http_ms',direct),('gateway_upstream_ms',observed)]:
        errors=[abs(v-200) for v in values]
        report[name]={'samples':values,'absolute_error_ms':{'p50':percentile(errors,.5),'p95':percentile(errors,.95),'max':max(errors)}}
    report['passed']=all(abs(v-200)<=20 for v in observed);report['load_end']=os.getloadavg()
finally: control(original)
Path('artifacts/timing-calibration.json').write_text(json.dumps(report,indent=2)+'\n')
print(json.dumps({k:v for k,v in report.items() if k not in ('direct_http_ms','gateway_upstream_ms')},indent=2))
assert report['passed']
