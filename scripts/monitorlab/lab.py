"""No install required. See README.md for scope, credentials and test prerequisites."""
import argparse
import csv
import fnmatch
import http.client
import json
import math
import os
import re
import sys
import time
import uuid
from collections import Counter
from pathlib import Path
from urllib.parse import quote, urlsplit
from cases import CAT, ROOT, PROFILES, build, config

API='/api/v1/'
OAS=json.loads((ROOT/'internal/server/openapi.json').read_text(encoding='utf8'))
VERSION=OAS['info']['version']
CASES=build()
REQUIRED=OAS['paths'][API+'probe']['post']['responses']['200']['content']['application/json']['schema']['required']

class Failure(Exception):
    pass

def need(ok,msg):
    if not ok:
        raise Failure(msg)

def number(v):
    return type(v) in (int,float) and math.isfinite(v)

class Client:
    def __init__(self):
        self.token=os.environ.get('UK_TOKEN','')
        self.u=u=urlsplit(os.environ.get('UK_URL',''))
        need(u.hostname and u.username is None and not u.query and not u.fragment,'set UK_URL without credentials')
        need(u.scheme=='https' or (u.scheme=='http' and u.hostname in ('127.0.0.1','::1')),'HTTPS required except on loopback')
        need(self.token and self.token.isascii() and self.token.isprintable(),'set UK_TOKEN')
        self.last=0

    def call(self,path,body=None):
        # Do not follow redirects or inherit HTTP proxy settings. Never log raw responses.
        time.sleep(max(0,0.25-(time.monotonic()-self.last)))
        self.last=time.monotonic()
        cls=http.client.HTTPSConnection if self.u.scheme=='https' else http.client.HTTPConnection
        c=cls(self.u.hostname,self.u.port,timeout=45)
        try:
            c.request('POST' if body is not None else 'GET',self.u.path.rstrip('/')+API+path,
                      None if body is None else json.dumps(body).encode(),
                      {'Authorization':'Bearer '+self.token,'Content-Type':'application/json'})
            r=c.getresponse()
            need(r.status==200,'HTTP '+str(r.status))
            data=r.read(8*1024*1024+1)
            need(len(data)<=8*1024*1024,'response exceeds 8 MiB')
            result=json.loads(data)
            need(isinstance(result,dict),'invalid response shape')
            return result
        finally:
            c.close()

def inventory(client):
    opts=client.call('monitor_options')
    profiles=client.call('app_profiles')['items']
    a={(t,k) for t,keys in opts.items() for k in keys}
    b={(t,k) for t,keys in CAT['options'].items() for k in keys}
    def fields(ps):
        return {(p['id'],f['key'],f['type']) for p in ps for f in p['fields']}
    need(set(opts)==set(CAT['options']) and a==b,'monitor_options drift '+str(sorted(a^b)[:20]))
    need(fields(profiles)==fields(PROFILES),'app_profiles drift '+str(sorted(fields(profiles)^fields(PROFILES))[:20]))
    print('Catalog OK:',len(opts),'types,',len(a),'type/options,',len(fields(profiles)),'profile fields')

def assess(result,want):
    for key in REQUIRED:
        need(key in result,'missing '+key)
    need(number(result['latency_ms']) and result['latency_ms']>=0,'invalid latency')
    need(type(result['degraded']) is bool and isinstance(result['detail'],str),'invalid result')
    for key in ('vote','reason','degraded','depth'):
        if key in want: need(result[key]==want[key],'unexpected '+key)
    if want.get('tls'): need((result.get('tls') or {}).get('version'),'no TLS handshake')
    m=result.get('metrics',{})
    if 'http' in want: need(m.get('http.status')==want['http'],'wrong HTTP status')
    if 'value' in want: need(number(m.get('value')) and m['value']==want['value'],'wrong value')
    if 'metric' in want: need(number(m.get(want['metric'])),'missing/non-numeric '+want['metric'])
    if 'field' in want:
        need(number(m.get('app.'+want['field'])),'missing application metric')
        need(m.get('app.'+want['field'])==m['value'],'missing or mismatched field')
        need((m.get('value.counter')==1)==want['counter'],'wrong counter classification')
    return dict(vote=result['vote'],latency_ms=result['latency_ms'],depth=result['depth'],
                **({'value':m['value']} if number(m.get('value')) else {}))

def run_one(client,c,slot,exact=None):
    t=c['type']
    w=c['expect'].copy()
    if c['mode']=='config':
        text=config(t,c['opts'],c['target'])
        d=client.call('config/validate',{'text':text})
        ds=d['diagnostics']
        need(isinstance(ds,list),'invalid diagnostics')
        errs=[x for x in ds if x['severity']=='error']
        need((not errs)==w['valid'],'unexpected validation: '+','.join(str(x.get('code','?')) for x in errs[:4]))
        return {'valid':not errs}
    target=slot.get('target','')
    if c['mode']=='state':
        need(re.fullmatch(r'[A-Za-z0-9_-][A-Za-z0-9_.-]*',target),'invalid monitor name')
        d=client.call('monitors/'+quote(target,safe=''))
        row=d['row']
        need(row['name']==target and row['written_type']==t and not row['disabled'],'wrong or disabled monitor')
        need(row['status']==w['status'] and row['state_type']=='hard','unexpected status or not yet hard')
        if t=='COMPOSITE':
            need(int(d['opts'].get('need',0))==(1 if w['status']=='ok' else 2),'wrong quorum')
            need(set(d['opts']['members'].split(','))=={'qa-a','qa-b'},'wrong members')
        if t=='PUSH':need(d['push']['period_s']>0,'invalid period')
        return {'status':row['status']}
    opts=c['opts'].copy()
    if t=='MANUAL':need(target=='','MANUAL has no target')
    extra=slot.get('opts',{})
    # Preserve each assertion, selected field and protocol. Permit environment-specific bindings.
    editable={'user','password','database','community','auth-pass','priv-pass','key','secret','query','port','sensor','oid','fingerprint','authorized','service','basic','bearer','select','path'}
    for k,v in extra.items():
        need(k in editable and isinstance(v,str) and v,'invalid binding')
        if k=='query':need(t=='DNS','only DNS query may be overridden')
        if k in ('key','password','secret','community','auth-pass','priv-pass','basic','bearer'):
            need(re.fullmatch(r'\$\{secret:[a-zA-Z0-9._-]+\}',v),'use a server-side secret reference')
        opts[k]=v
    need(t=='MANUAL' or target,'missing target')
    if t=='SNMP' and 'sensor' in opts and 'port' in opts:raise Failure('use separate device slots')
    if t=='EXEC': need(target=='check_lab','only check_lab is supported')
    if t=='HTTP' and c['slot']=='http-fixture':
        need(slot.get('fixture') is True,'HTTP verbs require dedicated fixture=true')
    if t=='SNMP' and opts.get('version','2c') in ('1','2c'):
        opts.setdefault('community','${secret:lab_snmp}')
    if exact is not None:
        need(number(exact),'invalid exact value')
        w['value']=exact

    record=dict(name='lab-'+uuid.uuid4().hex[:16],type=t,target=target,interval='',area=None,opts=opts)
    d=client.call('probe',{'record':record,'message':''})
    return assess(d,w)

def execute(args,client,slots):
    results=[]
    for c in CASES.values():
        phase='probe' if args.action=='fixtures' else args.action
        if c['mode']!=phase or not fnmatch.fnmatchcase(c['id'],args.match):continue
        key=c['slot']
        slot=slots.get(key,{})
        if args.action=='fixtures' and not slot: continue
        r=dict(id=c['id'],phase=args.action)
        if phase!='config' and not slot:
            r.update(status='SKIP',reason='missing slot '+key)
        else:
            try:
                exact=slot.get('values',{}).get(c['expect'].get('field'))
                r.update(status='PASS',observed=run_one(client,c,slot,exact))
            except Exception as e:
                r.update(status='FAIL',reason=str(e) if isinstance(e,Failure) else type(e).__name__)
        print(c['id'],r['status'],r.get('reason',''),flush=True)
        results.append(r)
        if r.get('reason') in ('HTTP 401','HTTP 403','HTTP 429'):break
    need(results,'no matching cases')
    counts=Counter(r['status'] for r in results)
    print(dict(counts))
    if args.report:
        with open(args.report,'x',encoding='utf8') as f:
            json.dump(dict(api=VERSION,counts=counts,results=results),f,ensure_ascii=False,indent=2)
    return 1 if counts['FAIL'] else 2 if counts['SKIP'] else 0

def main():
    a=argparse.ArgumentParser(description=__doc__)
    a.add_argument('action',choices=['list','slots','catalog','config','probe','state','fixtures'])
    a.add_argument('--match',default='*')
    a.add_argument('--targets',type=Path)
    a.add_argument('--report',type=Path)
    a.add_argument('--confirm-lab',action='store_true')
    args=a.parse_args()
    if args.action=='list':
        w=csv.writer(sys.stdout,lineterminator='\n')
        w.writerow(['ID','类型','阶段','API','环境键','测试输入','预期','说明'])
        for c in CASES.values():
            if fnmatch.fnmatchcase(c['id'],args.match):
                api={'config':'POST config/validate','probe':'POST probe','state':'GET monitors/{name}'}[c['mode']]
                w.writerow([c['id'],c['type'],c['mode'],api,c['slot'] if c['mode']!='config' else '',json.dumps({'target':c['target'],'opts':c['opts']}),json.dumps(c['expect']),c['note']])
        return 0
    if args.action=='slots':
        print(json.dumps({k:None for k in sorted({c['slot'] for c in CASES.values() if c['mode']!='config'})},indent=2))
        return 0
    need(not args.report or not args.report.exists(),'report already exists')
    if args.action!='catalog':need(args.confirm_lab,'use --confirm-lab only on your own test environment')
    if args.action in ('probe','state'):need(args.targets,'provide --targets')
    client=Client()
    inventory(client)
    if args.action=='catalog':return 0
    slots=json.loads(args.targets.read_text(encoding='utf8')) if args.targets else {}
    need(isinstance(slots,dict),'expected an object of target slots')
    if args.action=='fixtures':
        need(client.u.hostname in ('127.0.0.1','::1'),'run on the same host as Unagikuma')
        from fixtures import serving,PAGES
        with serving() as local:
            for key,page in PAGES.items():local[key].update(fixture=True,values=page['values'])
            return execute(args,client,local)
    return execute(args,client,slots)

if __name__=='__main__':
    try:sys.exit(main())
    except Exception as e:
        print('STOP:',str(e) if isinstance(e,Failure) else type(e).__name__,file=sys.stderr)
        sys.exit(1)
