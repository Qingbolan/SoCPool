#!/usr/bin/env python3
"""Independently count Mock receipts in the same half-open benchmark windows."""
import argparse
import datetime as dt
import json
from pathlib import Path
import statistics

def stamp(value): return dt.datetime.fromisoformat(value.replace('Z','+00:00'))
def main():
    p=argparse.ArgumentParser();p.add_argument('benchmark');p.add_argument('truth');p.add_argument('--output',default='artifacts/mock-reconciliation.json');a=p.parse_args()
    benchmark=json.loads(Path(a.benchmark).read_text())
    events=[e for line in Path(a.truth).read_text().splitlines() if (e:=json.loads(line)).get('event')=='received']
    for e in events: e['at']=stamp(e['at'])
    rounds=[]
    for r in benchmark['rounds']:
        start,end=stamp(r['window']['from']),stamp(r['window']['to'])
        receipts=[e for e in events if start<=e['at']<end]
        groups={'mock-project':receipts}
        for e in receipts:groups.setdefault(e.get('resource_domain','unattributed'),[]).append(e)
        domains={}
        for name,es in groups.items():
            times=sorted(e['at'] for e in es);gaps=[(y-x).total_seconds()*1000 for x,y in zip(times,times[1:])]
            domains[name]={'receipts':len(es),'rate_per_second':len(es)/r['window']['seconds'],'minimum_gap_ms':min(gaps) if gaps else None,'mean_gap_ms':statistics.mean(gaps) if gaps else None}
        rounds.append({'round':r['round'],'gateway_attempt_starts':sum(r['starts'].values()),'mock_receipts':len(receipts),'boundary_difference':len(receipts)-sum(r['starts'].values()),'domains':domains})
    result={'method':'Independent Mock received events; identical half-open UTC windows. Receipt gaps include network jitter; dispatch gap is the contract boundary. No post-hoc tolerance changes.','rounds':rounds}
    Path(a.output).write_text(json.dumps(result,indent=2)+'\n');print(json.dumps(result,indent=2))
if __name__=='__main__':main()
