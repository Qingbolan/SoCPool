#!/usr/bin/env python3
"""Create missing development secrets without replacing existing values."""
from pathlib import Path
import os
import secrets
p=Path('.env')
existing=p.read_text() if p.exists() else ''
keys={line.split('=',1)[0] for line in existing.splitlines() if '=' in line}
values={'DATABASE_URL':'postgres://socpool:socpool@localhost:54329/socpool?sslmode=disable','SOCPOOL_ENCRYPTION_KEY':secrets.token_hex(32),'SOCPOOL_HMAC_KEY':secrets.token_hex(32)}
values['SOCPOOL_ACCESS_PASSWORD']=secrets.token_urlsafe(18)
values.update({f'SOCPOOL_TOKEN_{c}':'sp_'+secrets.token_urlsafe(32) for c in 'ABCD'})
values.update({f'MOCK_UPSTREAM_KEY_{c}':secrets.token_urlsafe(32) for c in 'ABCD'})
missing={k:v for k,v in values.items() if k not in keys}
if missing:
    fd=os.open(p,os.O_CREAT|os.O_APPEND|os.O_WRONLY,0o600)
    with os.fdopen(fd,'w') as f:
        if existing and not existing.endswith('\n'): f.write('\n')
        f.write(''.join(f'{k}={v}\n' for k,v in missing.items()))
    print(f'Created {len(missing)} missing configuration entries; existing values preserved')
else: print('.env is complete; preserved')

p.chmod(0o600)
