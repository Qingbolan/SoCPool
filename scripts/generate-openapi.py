#!/usr/bin/env python3
"""Deterministic contract source; regenerate web types with npm run types."""
import json
from pathlib import Path
S = {'type': 'string'}
N = {'type': 'number'}
I = {'type': 'integer'}
B = {'type': 'boolean'}
NULL_N = {'type': ['number', 'null']}
NULL_S = {'type': ['string', 'null']}
def obj(props, required=True):
    return {'type': 'object', 'properties': props, **({'required': list(props)} if required else {})}
def ref(name): return {'$ref': '#/components/schemas/' + name}
def array(schema): return {'type': 'array', 'items': schema}
timing = obj({k: N if k in ['queue_time_ms', 'retry_wait_ms'] else NULL_N for k in ['queue_time_ms', 'retry_wait_ms', 'upstream_latency_ms', 'upstream_total_ms', 'end_to_end_ms', 'job_latency_ms', 'gateway_exclusive_ms', 'first_output_ms', 'ttft_ms']})
schemas = {
 'Timing': timing,
 'Usage': obj({'input_tokens': NULL_N, 'output_tokens': NULL_N, 'cached_tokens': NULL_N, 'source': S}),
 'Request': obj({**{k:S for k in ['request_id','tenant_id','run_id','experiment_id','batch_id','custom_id','task_id','method_id','endpoint','model','kind','mode','status','accepted_at','ready_at','deadline','upstream_outcome','delivery_outcome','error_code','measurement_quality','process_epoch']}, **{k:I for k in ['version','lease_epoch','attempt_count']}, 'stream':B,'cancel_requested':B,'finished_at':NULL_S,'timing':ref('Timing')}),
 'Attempt': obj({**{k:S for k in ['attempt_id','request_id','tenant_id','grant_id','grant_alias','owner_snapshot','intent_at','state','failure_phase','retry_reason','measurement_quality','process_epoch']}, **{k:I for k in ['ordinal','lease_epoch','policy_version','upstream_status']},'domain_snapshot':array(S),'start_at':NULL_S,'end_at':NULL_S,'duration_ms':NULL_N,'ttfb_ms':NULL_N,'first_output_ms':NULL_N,'usage':ref('Usage')}),
 'Grant': obj({**{k:S for k in ['id','alias','owner_id','project_id','base_url','status','reason','expires_at','authorization_ref']},'members':array(S),'domains':array(S),'models':{'type':'object','additionalProperties':array(S)},'version':I,'shared':B,'share':N}),
 'Experiment': obj({k:S for k in ['id','tenant_id','name','created_at']}),
 'Run':obj({**{k:S for k in ['id','tenant_id','experiment_id','mode','policy_hash','created_at','status']},'manifest':{'type':'object','additionalProperties':True},'finished_at':NULL_S,'client_wall_ms':NULL_N,'samples':NULL_N}),
 'Stats':obj({'schema_version':I,'snapshot_id':S,'snapshot_version':S,'as_of':S,'filter':obj({**{k:S for k in ['from','to']},**{k:S for k in ['run_id','experiment_id','model','method','mode','state']}}),'counts':{'type':'object','additionalProperties':I},'success_rate':NULL_N,'success_rate_denominator':S,'latency':obj({'field':S,'population':S,'unit':S,'observed':I,'missing':I,'p50':NULL_N,'p95':NULL_N,'p99':NULL_N}),'parallelism':obj({'cumulative_api_ms':NULL_N,'observed_sum_ms':N,'duration_missing_count':I,'api_active_ms':NULL_N,'observed_active_ms':N,'effective_parallelism':NULL_N,'intervals_missing':I,'clock_domains':I}),'usage':obj({'input_tokens':NULL_N,'output_tokens':NULL_N,'input_observed':I,'output_observed':I,'attempt_denominator':I}),'client_wall_ms':NULL_N,'critical_path_ms':NULL_N,'critical_path_missing_reason':S}),
 'Error':obj({'error':obj({'code':S,'message':S,'request_id':S,'retryable':B})}),
 'Inference':obj({'model':S,'messages':array({'type':'object','additionalProperties':True}),'input':{},'stream':B,'store':{'const':False},'max_tokens':I,'max_output_tokens':I},False),
 'BatchItem':obj({'custom_id':S,'endpoint':S,'body':ref('Inference')}),
}
error_fields=schemas['Error']['properties']['error']['properties']
error_fields.update({'code':{'oneOf':[S,I]},'gateway_code':S,'type':S,'upstream_status':I})
schemas['Attempt']['properties'].update({'upstream_code':{'oneOf':[S,I]},'upstream_type':S,'retry_after':S})
paths={}
def endpoint(method,path,summary,schema=None,body=None,code='200',tag='Management'):
    op={'operationId': method+'_'+path.replace('/','_').replace('{','').replace('}',''), 'summary':summary,'tags':[tag],'security':[{'gatewayToken':[]},{'sessionCookie':[]}], 'responses':{code:{'description':'Success','content':{'application/json':{'schema':schema or {'type':'object','additionalProperties':True}}}}, **{str(c):{'description':d,'content':{'application/json':{'schema':ref('Error')}}} for c,d in [(400,'Invalid request or unsupported capability'),(401,'Authentication required'),(404,'Missing or inaccessible object'),(409,'Idempotency or version conflict'),(413,'Body too large'),(429,'Capacity reached'),(503,'Service unavailable')]}}}
    if '{id}' in path:op['parameters']=[{'in':'path','name':'id','required':True,'schema':S}]
    if body:op['requestBody']={'required':True,'content':{'application/json':{'schema':body}}}
    paths.setdefault(path,{})[method]=op
credential = {**S,'format':'password','writeOnly':True,'minLength':1}
endpoint('get','/auth/options','Supported login credentials',schema=obj({'soclaas_key':B}),tag='Authentication')
paths['/auth/options']['get']['security']=[]
endpoint('post','/auth/login','Sign in with a personal SoCLaaS key or original gateway token and shared password',
         schema={'oneOf':[obj({'principal':{'type':'object'},'csrf':S,'profile':S,'policy_hash':S}),obj({'redirect':S})]},
         body=obj({'token':credential,'password':credential}),tag='Authentication')
paths['/auth/login']['post']['security']=[]
for p in ['chat/completions','responses','embeddings']:endpoint('post','/v1/'+p,'Forward '+p+'; SSE when stream=true',body=ref('Inference'),tag='Inference')
endpoint('get','/v1/models','Authorized models and endpoint support',tag='Inference')
for method,path,summary,schema in [
 ('get','/api/v1/requests','Tenant request ledger',None),('get','/api/v1/requests/{id}','Request and measurement quality',{'allOf':[ref('Request'),obj({'schema_version':I,'ttft_missing_reason':S})]}),('get','/api/v1/requests/{id}/attempts','Ordered attempts',obj({'data':array(ref('Attempt'))})),('post','/api/v1/requests/{id}/cancel','Cancel a request',None),
 ('post','/api/v1/batches','Atomically accept encrypted non-streaming JSONL',None),('get','/api/v1/batches','List batches',None),('get','/api/v1/batches/{id}','Batch aggregate states',None),('get','/api/v1/batches/{id}/results','Immutable results, signed cursor; 410 after expiry',None),('post','/api/v1/batches/{id}/cancel','Cancel queued and active items',None),
 ('post','/api/v1/experiments','Create experiment',ref('Experiment')),('get','/api/v1/experiments','List experiments',obj({'data':array(ref('Experiment'))})),('post','/api/v1/experiments/{id}/runs','Freeze a new run manifest',ref('Run')),('get','/api/v1/experiments/{id}/runs','List runs',obj({'data':array(ref('Run'))})),('get','/api/v1/runs/{id}','Read a frozen run',ref('Run')),('post','/api/v1/runs/{id}/finish','Idempotently record client wall time',ref('Run')),
 ('get','/api/v1/runs/{id}/stats','Run metrics with denominators and missing observations',ref('Stats')),('get','/api/v1/experiments/{id}/stats','Experiment metrics',ref('Stats')),('get','/api/v1/models/stats','Model metrics',ref('Stats')),('get','/api/v1/runs/{id}/timeline','Attempt intervals with clock quality',None),('get','/api/v1/experiments/{id}/export','Frozen JSONL/CSV; 202 for large JSONL',None),('get','/api/v1/exports/{id}','Export lifecycle',None),('get','/api/v1/exports/{id}/content','Download encrypted-at-rest snapshot',None),
 ('get','/api/v1/usage','Consumption, contribution and statistical coverage',None),('get','/api/v1/pool/status','Scheduler capacity and domain constraints',None),('get','/api/v1/dashboard','Combined console snapshot',None),('get','/api/v1/events','Tenant event SSE with Last-Event-ID',None),('get','/api/v1/reports','Recipient-scoped weekly reports',None),('post','/api/v1/reports/generate','Generate previous week reports (admin)',None),('get','/api/v1/grants','Authorized resource summaries',obj({'data':array(ref('Grant'))})),('post','/api/v1/grants','Register a complete grant (admin)',ref('Grant')),('patch','/api/v1/grants/{id}','Update grant with If-Match version (admin)',ref('Grant')),('post','/api/v1/quota-domains/{id}/resume','Resume a verified domain (admin)',None),('get','/api/v1/audit','Redacted policy audit (admin)',None),('get','/api/v1/me','Current principal and CSRF token',None),('get','/metrics','Bounded Prometheus metrics (admin)',None)]:
    endpoint(method,path,summary,schema,code='202' if method=='post' and ('batches' in path or 'cancel' in path) else '201' if method=='post' and ('experiments' in path or path.endswith('/grants')) else '200')
for method,path,summary in [
 ('get','/api/v1/tokens','List own API tokens'),('post','/api/v1/tokens','Create token; plaintext returned once'),('delete','/api/v1/tokens/{id}','Revoke own API token'),('patch','/api/v1/reports/subscription','Update own weekly report subscription'),('post','/api/v1/grants/{id}/refresh','Refresh model capabilities through system quota'),('post','/api/v1/attempts/{id}/reconcile','Audit usage correction or confirmed remote completion'),('get','/api/v1/quota-domains','Read versioned quota contracts (admin)'),('patch','/api/v1/quota-domains/{id}','Change limits with If-Match; preserve outstanding charges (admin)')]:
 endpoint(method,path,summary)
paths['/api/v1/quota-domains/{id}']['patch']['parameters'].append({'in':'header','name':'If-Match','required':True,'schema':S})
batch=paths['/api/v1/batches']['post'];batch['requestBody']={'required':True,'content':{'application/x-ndjson':{'schema':S,'example':'{"custom_id":"q1","endpoint":"/v1/chat/completions","body":{"model":"mock-chat","messages":[{"role":"user","content":"2+2?"}]}}\n'}}};batch['parameters']=[{'in':'header','name':'Idempotency-Key','required':True,'schema':S}]
paths['/api/v1/grants/{id}']['patch']['parameters'].append({'in':'header','name':'If-Match','required':True,'schema':S})
paths['/api/v1/grants/{id}']['patch']['requestBody']={'required':True,'content':{'application/json':{'schema':{'type':'object','additionalProperties':True}}}}
for path in ['/api/v1/requests','/api/v1/experiments','/api/v1/experiments/{id}/runs','/api/v1/batches','/api/v1/reports']:
 paths[path]['get'].setdefault('parameters',[]).extend([{'in':'query','name':'limit','schema':{'type':'integer','minimum':1,'maximum':1000,'default':100}},{'in':'query','name':'cursor','schema':S}])
for path in ['/api/v1/requests','/api/v1/experiments/{id}/export']:
 paths[path]['get'].setdefault('parameters',[]).extend([{'in':'query','name':k,'schema':S} for k in ['run_id','method','model','mode','state','from','to']])
document={'openapi':'3.1.0','info':{'title':'SoCPool shared inference gateway','version':'1.0.0','description':'One active scheduler. Fairness is measured in upstream attempt starts, not tokens. Unknown observations are null. Real routing requires deployment-provided authorized grants.'},'servers':[{'url':'http://localhost:8080'}],'paths':paths,'components':{'schemas':schemas,'securitySchemes':{'gatewayToken':{'type':'http','scheme':'bearer'},'sessionCookie':{'type':'apiKey','in':'cookie','name':'socpool_session'}}}}
document['components']['securitySchemes']['soclaasKey']={'type':'http','scheme':'bearer','description':'Active owner key on the local SoCLaaS profile only.'}
for path, methods in paths.items():
    if path.startswith('/v1/'):
        for op in methods.values():
            op['security'].append({'soclaasKey':[]})
            if path!='/v1/models':
                op['responses']['default']={'description':'Upstream 4xx/5xx or gateway failure','content':{'application/json':{'schema':ref('Error')}}}
                op['responses']['429']['headers']={'Retry-After':{'schema':S,'description':'When an upstream retry time or local cooldown is known'}}
Path('docs/openapi.json').write_text(json.dumps(document,indent=2)+'\n')
