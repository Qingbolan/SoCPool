#!/usr/bin/env python3
"""Run the installed official SDK against the real gateway and Mock HTTP server."""
import json
import os
import openai
from openai import OpenAI

client=OpenAI(base_url=os.getenv('SOCPOOL_BASE_URL','http://localhost:8080')+'/v1',api_key=os.environ['SOCPOOL_TOKEN_A'],max_retries=0)
chat=client.chat.completions.create(model='mock-chat',messages=[{'role':'user','content':'2+2?'}])
assert chat.choices[0].message.content=='4'
chunks=list(client.chat.completions.create(model='mock-chat',messages=[{'role':'user','content':'2+2?'}],stream=True,stream_options={'include_usage':True}))
assert ''.join(c.choices[0].delta.content or '' for c in chunks if c.choices)=='A shared pool. 4'
assert any(c.usage and c.usage.total_tokens==20 for c in chunks)
response=client.responses.create(model='mock-chat',input='2+2?',store=False)
assert response.output_text=='4'
events=list(client.responses.create(model='mock-chat',input='2+2?',store=False,stream=True))
assert any(e.type=='response.completed' for e in events)
assert ''.join(e.delta for e in events if e.type=='response.output_text.delta')=='A shared pool. 4'
embedding=client.embeddings.create(model='mock-embedding',input='shared inference',encoding_format='float')
assert len(embedding.data[0].embedding)==4
assert len(list(client.models.list()))==2
print(json.dumps({'sdk':'openai','version':openai.__version__,'passed':['chat','chat_stream_usage','responses','responses_stream','embeddings','models']},indent=2))
