#!/usr/bin/env python3
"""HTTP fairness acceptance: four durable queues, fixed short-latency Mock, per-round evidence."""
import argparse
import concurrent.futures
import datetime as dt
import json
import hashlib
import math
import os
import platform
from pathlib import Path
import random
import statistics
import subprocess
import time
import urllib.request
import uuid

BASE = os.getenv('SOCPOOL_BASE_URL', 'http://localhost:8080')
def http(path, tenant, body=None, headers=None, method=None):
    data = None if body is None else body if isinstance(body, bytes) else json.dumps(body).encode()
    req = urllib.request.Request(BASE + path, data=data, method=method, headers={'Authorization': 'Bearer ' + os.environ['SOCPOOL_TOKEN_' + tenant], 'Content-Type': 'application/json', **(headers or {})})
    with urllib.request.urlopen(req, timeout=120) as res:
        return json.load(res)
def utc(): return dt.datetime.now(dt.timezone.utc)
def stamp(s): return dt.datetime.fromisoformat(s.replace('Z', '+00:00'))
def version(cmd):
    try: return subprocess.check_output(cmd, text=True, stderr=subprocess.DEVNULL).strip()
    except Exception: return 'not available'
def bootstrap(xs, seed=42):
    if len(xs) < 2: return None
    rng = random.Random(seed)
    means = sorted(statistics.mean(rng.choices(xs, k=len(xs))) for _ in range(10000))
    return [means[249], means[9749]]
def run_round(args, index):
    items = math.ceil((args.warmup + args.duration + 10) * args.capacity / 4 * 1.2)
    if items > 10000: raise ValueError('Batch would exceed 10,000 items')
    handles = {}
    for tenant in 'ABCD':
        exp = http('/api/v1/experiments', tenant, {'name': f'Fairness acceptance {index} · {tenant}'})
        run = http('/api/v1/experiments/' + exp['id'] + '/runs', tenant, {'mode':'throughput','manifest':{'fixture':'four-backlogged-tenants-v1','seed':42,'expected_capacity':args.capacity,'warmup_seconds':args.warmup,'measurement_seconds':args.duration,'mock_latency_ms':100,'round':index}})
        handles[tenant] = {'experiment_id':exp['id'],'run_id':run['id']}
    body = {'model':'mock-chat','messages':[{'role':'user','content':'2+2?'}]}
    lines = b''.join(json.dumps({'custom_id':f'q{i}','endpoint':'/v1/chat/completions','body':body}).encode()+b'\n' for i in range(items))
    def submit(tenant):
        batch = http('/api/v1/batches',tenant,lines,{'Content-Type':'application/x-ndjson','Idempotency-Key':str(uuid.uuid4()),'X-Run-ID':handles[tenant]['run_id']})
        handles[tenant]['batch_id'] = batch['id']
    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool: list(pool.map(submit, 'ABCD'))
    print(f'Round {index}: four queues accepted; warming for {args.warmup}s', flush=True)
    time.sleep(args.warmup)
    start = utc(); monotonic_start=time.monotonic(); load_start=os.getloadavg()
    time.sleep(args.duration)
    elapsed=time.monotonic()-monotonic_start; end = utc(); load_end=os.getloadavg()
    for tenant, h in handles.items(): http('/api/v1/batches/' + h['batch_id'] + '/cancel',tenant,{})
    rates = {}; starts = {}; intervals = []
    for tenant,h in handles.items():
        timeline = http('/api/v1/runs/' + h['run_id'] + '/timeline',tenant)
        events = [stamp(a['start_at']) for a in timeline['data'] if a.get('start_at') and start <= stamp(a['start_at']) < end]
        starts[tenant] = len(events)
        rates[tenant] = len(events) / elapsed
        http('/api/v1/runs/' + h['run_id'] + '/finish',tenant,{'wall_ms':elapsed*1000,'samples':len(events),'status':'completed'})
        intervals += events
    intervals.sort()
    gaps = [(b-a).total_seconds()*1000 for a,b in zip(intervals,intervals[1:])]
    total = sum(rates.values()); target = args.capacity/4
    result = {'round':index,'window':{'from':start.isoformat(),'to':end.isoformat(),'seconds':elapsed,'wall_seconds':(end-start).total_seconds(),'load_start':load_start,'load_end':load_end},'starts':starts,'rates_per_second':rates,'total_rate':total,'utilization':total/args.capacity,'per_tenant_target':target,'fairness_pass':all(abs(v-target)<=target*.05 for v in rates.values()),'throughput_pass':total>=args.capacity*.95,'dispatch_gap_ms':{'minimum':min(gaps) if gaps else None,'mean':statistics.mean(gaps) if gaps else None},'handles':handles}
    print(json.dumps({k:v for k,v in result.items() if k!='handles'}),flush=True)
    return result
def main():
    parser=argparse.ArgumentParser();parser.add_argument('--duration',type=float,default=300);parser.add_argument('--warmup',type=float,default=30);parser.add_argument('--rounds',type=int,default=5);parser.add_argument('--capacity',type=float,default=16);parser.add_argument('--output',default='artifacts/benchmark.json');args=parser.parse_args()
    if args.duration<=0 or args.rounds<1 or args.warmup<0: parser.error('positive duration/rounds and nonnegative warmup required')
    out=Path(args.output);out.parent.mkdir(parents=True,exist_ok=True)
    mock=json.load(urllib.request.urlopen('http://localhost:8091/__control'));assert mock['header_delay']==100 and not mock.get('enforce_limits') and mock.get('status',0)<400, 'Throughput fixture requires 100 ms and no injected failures'
    report={'kind':'mock_http_acceptance','manifest':{'gateway_binary_sha256':hashlib.sha256(Path('bin/gateway').read_bytes()).hexdigest(),'mock_fixture':mock,'machine':platform.platform(),'processor':platform.processor(),'python':platform.python_version(),'go':version(['go','version','bin/gateway']),'postgres':version(['psql','-d','postgres','-Atc','select version()']),'git':version(['git','rev-parse','HEAD']),'schema_version':http('/readyz','A').get('schema_version'),'config_hash':http('/api/v1/me','A')['policy_hash'],'base_url':BASE,'warmup_seconds':args.warmup,'duration_seconds':args.duration,'rounds':args.rounds,'capacity':args.capacity,'mock_latency_ms':100,'max_inflight':64,'clock':'same-host UTC event boundaries; monotonic Python measurement interval and Go attempt durations','confidence_interval':'10,000 bootstrap resamples over independent rounds, seed=42'},'rounds':[]}
    try:
        for i in range(1,args.rounds+1):
            report['rounds'].append(run_round(args,i));out.write_text(json.dumps(report,indent=2)+'\n')
    finally: out.write_text(json.dumps(report,indent=2)+'\n')
    report['total_rate_ci95']=bootstrap([r['total_rate'] for r in report['rounds']]);report['passed']=all(r['fairness_pass'] and r['throughput_pass'] for r in report['rounds']);out.write_text(json.dumps(report,indent=2)+'\n');print(f'Evidence: {out} · passed={report["passed"]}',flush=True)
    if not report['passed']: raise SystemExit(1)
if __name__=='__main__': main()
