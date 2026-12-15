"""Deterministic test vectors, built locally from the project's own profiles."""
import json
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
CAT = json.loads((HERE / 'catalog.json').read_text(encoding='utf8'))
PROFILES = [json.loads(p.read_text(encoding='utf8')) for p in
            sorted((ROOT / 'internal/appprofile/profiles').glob('*.json'))]
RCODES='NOERROR FORMERR SERVFAIL NXDOMAIN NOTIMP REFUSED'.split()
HOST = 'lab.example.test'
HEAD = '$FILE revision=1\nqa-log IN CHANNEL log\ndefault IN POLICY chain=qa-log\nqa-a IN MANUAL status=up\nqa-b IN MANUAL status=down\n'
BASE = {
    'APP': {'app':'nginx','field':'active'}, 'SNMP':{'community':'lab-read','version':'2c'},
    'MANUAL':{'status':'up'},'COMPOSITE':{'members':'qa-a,qa-b','need':'1'},
    'PUSH':{'period':'5m','grace':'30s'}, 'RADIUS':{'secret':'lab-placeholder'},
    'SFTP':{'user':'lab','password':'lab-placeholder'},
    'UDP':{'template':'raw','send':'PING','expect':'PONG'},
    'DNS':{'query':HOST,'qtype':'A'}
}
TARGET = dict(HTTP='https://lab.example.test/health',TCP=HOST+':443',UDP=HOST+':19091',
              MANUAL='',PUSH='',COMPOSITE='',EXEC='check_lab',SERVICE='nginx',
              DOCKER='lab',TAILSCALE='lab',DOMAIN='example.org')
# Deliberately synthetic: option vectors are parsed only, never executed.
VALUES = dict(x.split('=',1) for x in """
timeout=5s retry=15s attempts=2 recover-attempts=2 degraded=800ms scope=wan parent=qa-a handler=check_lab
family=4 allow-metadata=no on-filtered=abstain authorized=yes method=HEAD body={} expect=200 keyword=ok
keyword-regex=^ok absent=bad json-path=$.n json-expect=42 json-expect-num=>0 assert-match=all
no-follow=yes insecure=no host=lab.example.test basic=lab:placeholder bearer=placeholder proxy=http://proxy.example.test:8080
cert-days=30 cert-critical-days=7 user-agent=lab header.Authorization=placeholder app=nginx field=active select=proxy=lab
warn=80 crit=90 change=20% compare=1h min=2 for=1m direction=up send=PING send-hex=50494e47
expect-hex=504f4e47 expect-regex=^PONG tls=yes servername=lab.example.test count=2 loss=10% rtt=150ms
size=64 fallback=off source=192.0.2.4 echo-timeout=1s accept-from=connected src-port=19099 host-check=off
expect-len=4 template=raw retransmit=1 query=lab.example.test qtype=AAAA rcode=NOERROR expect-all=192.0.2.4 aa=yes
min-answers=1 recurse=no max-offset=500ms max-stratum=5 community=lab-read version=2c oid=1.3.6.1.2.1.1.3.0
expect-num=>0 user=lab auth=sha auth-pass=lab-auth-test priv=aes priv-pass=lab-priv-test port=Gi0/1 sensor=Inlet
profile=entity value=util secret=lab-placeholder password=lab-placeholder role=master database=lab ssl=yes
service=lab path=/ws socket=/var/run/docker.sock days=30 critical-days=7 rdap=https://rdap.example.test/
whois=whois.example.test args=0 address=192.0.2.4 manager=system status=up message=ready period=5m grace=30s
members=qa-a,qa-b need=2 key=lab-placeholder
""".split())
VALUES['fingerprint']='SHA256:'+'A'*43
RULES = 'warn crit change compare min for direction'.split()

def option(t,k):
    o = BASE.get(t,{}).copy()
    v = VALUES[k]
    if k=='expect' and t in ['TCP','UDP','DNS','SNMP']:
        v={'DNS':'192.0.2.4','SNMP':'42'}.get(t,'PONG')
    if k=='assert-match':
        o['assert.1'] = 'contains ok'
    if k.startswith('json-expect'):
        o['json-path']='$.n'
    if k in RULES:
        if t=='HTTP': o['json-path']='$.n'
        if t=='REDIS': o['field']='connected_clients'
        if t in ('POSTGRES','MYSQL'): o.update(query='SELECT 42',user='lab')
        if k in ('min','direction','compare'): o['change']='20%'
        if k=='for': o['warn']='80'
    if k=='select': o.update(app='haproxy',field='sessions')
    if t=='HTTP' and k=='field': o['app']='nginx'
    if t=='REDIS' and k=='field': v='connected_clients'
    if t in ('POSTGRES','MYSQL') and k=='query':
        v='SELECT 42'
        o['user']='lab'
    if k=='send-hex': o.pop('send',None)
    if k=='key': o.pop('password',None)
    if k=='servername': o['tls']='yes'
    if k=='password': o['user']='lab'
    if t=='SNMP':
        if k in ['user','auth','auth-pass','priv','priv-pass']:
            o=dict(version='3',user='lab',auth='sha',**{'auth-pass':'lab-auth-test'})
            if k.startswith('priv'): o.update(priv='aes',**{'priv-pass':'lab-priv-test'})
        if k=='value': o['port']='Gi0/1'
        if k=='profile': o['sensor']='Inlet'
    o[k]=v
    return o

def config(t,o,target):
    def quote(x):
        return '"'+x.replace('\\','\\\\').replace('"','\\"')+'"'
    line='qa-case IN '+t+(' '+quote(target) if target else '')
    return (HEAD.replace('qa-log IN', '$DIALECT huawei\nqa-log IN') if target.endswith(':dnsix') else HEAD)+line+''.join(' '+k+'='+quote(v) for k,v in o.items())+'\n'

def build():
    out={}
    def add(t,s,opts=None,slot=None,mode='probe',expect=None,note='',target=None):
        cid=t+'.'+s
        if cid in out: raise ValueError(cid)
        v=dict(id=cid,type=t,mode=mode,slot=slot or t,opts=opts if opts is not None else BASE.get(t,{}),
               target=TARGET.get(t,HOST) if target is None else target,note=note,
               expect=expect or ({'vote':'ok','degraded':False} if mode=='probe' else {'valid':True}))
        out[cid]=v
    for t,keys in CAT['options'].items():
        for k in sorted(set(keys)):
            add(t,'opt.'+k,option(t,k),mode='config',note='配置校验 '+k)
        if t not in ('PUSH','COMPOSITE','APP','SNMP','RADIUS','SFTP','EXEC','DNS'):
            add(t,'base')
    for p in PROFILES:
        a=p['id']
        t='REDIS' if a=='redis' else 'APP'
        for f in p['fields']:
            key=f['key']
            o={'field':key}
            if t=='APP': o['app']=a
            want={'vote':'ok','metric':'value','field':key,'counter':f['type']=='counter'}
            add(t,a+'.'+key,o,a,expect=want,note=f.get('label_zh',f['label'])+' '+p['docs'])
    for k,o in [('discover',{}),('field',{'field':'qa_value'}),('labels',{'field':'qa_value','select':'site=lab'})]:
        add('APP','metrics.'+k,dict(app='metrics',**o),'metrics',expect={'vote':'ok',**({'value':42} if o else {})})
    for m in 'GET HEAD OPTIONS POST PUT PATCH DELETE'.split():
        add('HTTP','method.'+m,{'method':m,'expect':'200','no-follow':'yes'},'http-fixture',expect={'vote':'ok','http':200})
    for k,o in [('keyword',{'keyword':'ready'}),('absent',{'absent':'offline'}),('regex',{'keyword-regex':'rea.y'}),
                ('json',{'json-path':'$.state','json-expect':'ready'}),('number',{'json-path':'$.n','json-expect-num':'=42'}),
                ('all',{'assert-match':'all','assert.1':'contains ready','assert.2':'json $.n eq 42'}),
                ('any',{'assert-match':'any','assert.1':'contains offline','assert.2':'json $.n eq 42'})]:
        add('HTTP',k,o,'http-fixture')
    for k,o,why in [('wrong',{'keyword':'offline'},'assert_failed'),('missing',{'json-path':'$.missing'},'assert_failed'),
                    ('status',{'expect':'503'},'http_status')]:
        add('HTTP','negative.'+k,o,'http-fixture',expect={'vote':'fail','reason':why})
    for k,v in [('exists',''),('eq',' ready'),('ne',' bad'),('contains',' ead'),('not-contains',' bad'),('regex',' ^rea')]:
        add('HTTP','json.'+k,{'assert.1':'json $.state '+k+v},'http-fixture')
    for k,v in [('gt','>41'),('ge','>=42'),('lt','<43'),('le','<=42'),('eq','=42'),('ne','!=41')]:
        add('HTTP','num.'+k,{'assert.1':'json $.n num '+v},'http-fixture')
        add('SNMP','num.'+k,{'assert.1':'num '+v},'snmp42')
    for t in ('TCP','UDP','HTTP','SNMP'):
        for k,v in [('contains','ON'),('not-contains','bad'),('regex','^PO'),('hex','504f')]:
            if t in ('HTTP','SNMP') and k=='hex': continue
            o={'assert.1':k+' '+({'contains':'ready','not-contains':'bad','regex':'rea.y'}[k] if t=='HTTP' else v)}
            if t in ('TCP','UDP'): o['send']='PING'
            if t=='UDP': o['template']='raw'
            add(t,'assert.'+k,o,'http-fixture' if t=='HTTP' else ('snmp-text' if t=='SNMP' else t))
    for t in ('TCP','UDP'):
        for k,o in [('plain',dict(send='PING',expect='PONG')),('hex',{'send-hex':'50494e47','expect-hex':'504f4e47'}),
                    ('regex',{'send':'PING','expect-regex':'^PONG'}),('negative',dict(send='PING',expect='FAIL'))]:
            if t=='UDP': o['template']='raw'
            add(t,'echo.'+k,o,expect={'vote':'fail','reason':'assert_failed'} if k=='negative' else None)
    for q in 'A AAAA CNAME MX NS TXT SOA PTR SRV CAA'.split():
        add('DNS',q,{'query':'qa.test','qtype':q,'rcode':'NOERROR','min-answers':'1'},'dns-'+q)
    for rc in RCODES:
        add('DNS','rcode.'+rc,dict(query=rc.lower()+'.test',rcode=rc),'rcode-'+rc)
    for e in CAT['udp']:
        for word in [e['Keyword']]+(e['Aliases'] or []):
            o={'authorized':'yes'} if e['Template'] in ('echo','ntp','dns','snmp','sunrpc','tftp') else {}
            if e['Template'] in ('snmp','snmptrap'): o['community']='lab-read'
            if e['Template']=='dns':o['query']=HOST
            add('UDP','keyword.'+word,o,mode='config',target=HOST+':'+word,note=e['ServiceZH']+' / '+str(e['Port']))
    for tpl in 'echo time tftp sunrpc dns ntp snmp snmptrap syslog sip a2s radius l1 raw'.split():
        o=dict(template=tpl)
        if tpl=='radius':o['secret']='${secret:lab_radius}'
        if tpl in ('snmp','snmptrap'):o['community']='${secret:lab_snmp}'
        if tpl=='raw':o.update(send='PING',expect='PONG')
        add('UDP','template.'+tpl,o,'udp-'+tpl,expect={'vote':'ok','depth':'L1' if tpl in ('l1','syslog','snmptrap') else 'L2' if tpl=='raw' else 'L3'})
    for version in ['1','2c','3','3-discovery']:
        o={'version':version}
        if version=='3':o.update(user='lab',auth='sha256',**{'auth-pass':'${secret:lab_auth}'})
        elif version!='3-discovery':o['community']='${secret:lab_snmp}'
        add('SNMP','v'+version,o,'snmp-'+version)
    for alg in ['md5','sha','sha1','sha256','sha512']:
        add('SNMP','auth.'+alg,{'version':'3','user':'lab','auth':alg,'auth-pass':'${secret:lab_auth}'},'auth-'+alg)
    for alg in ['des','aes','aes128']:
        add('SNMP','priv.'+alg,{'version':'3','user':'lab','auth':'sha','auth-pass':'${secret:lab_auth}','priv':alg,'priv-pass':'${secret:lab_priv}'},'priv-'+alg)
    for k in ['entity','huawei','h3c','cisco']:
        add('SNMP','sensor.'+k,dict(sensor='Inlet',profile=k),k,expect={'vote':'ok','metric':'value'})
    for k,m in [('state','if.oper'),('in','if.in_octets'),('out','if.out_octets'),('util','if.speed_bps')]:
        add('SNMP','port.'+k,dict(port='Gi0/1',**({} if k=='state' else {'value':k})),'snmp-port',expect={'vote':'ok','metric':m})
    for k in ('eq','ne'):
        add('SNMP','text.'+k,{'assert.1':k+(' PONG' if k=='eq' else ' FAIL')},'snmp-text')
    for t in ('POSTGRES','MYSQL'):
        add(t,'query',dict(query='SELECT 42',user='lab',password='${secret:lab_db}'),t+'-query',expect={'vote':'ok','value':42})
    for k in ['master','replica','sentinel']:
        add('REDIS','role.'+k,dict(role=k),'redis-'+k)
    for k in ['system','pm2']: add('SERVICE',k,dict(manager=k),'service-'+k)
    for k in ['password','key']:add('SFTP',k,{'user':'lab',k:'${secret:lab_sftp_'+k+'}'},'sftp-'+k)
    add('RADIUS','status',dict(secret='${secret:lab_radius}'))
    for code,(vote,why) in enumerate([('ok','ok'),('ok','plugin_warning'),('fail','plugin_critical'),('abstain','plugin_unknown')]):
        add('EXEC','exit'+str(code),{'args':str(code)},expect={'vote':vote,'reason':why,'degraded':code==1})
    add('MANUAL','down',dict(status='down'),expect={'vote':'fail','reason':'assert_failed'})
    for t,scenario,status in [('PUSH','received','ok'),('PUSH','overdue','critical'),('PUSH','recovered','ok'),
                              ('COMPOSITE','one-of-two','ok'),('COMPOSITE','both-required','critical')]:
        add(t,scenario,slot=t+'-'+scenario,mode='state',expect={'status':status})
    for t,o in [('COMPOSITE',dict(members='qa-a,qa-b',need='3')),('PUSH',dict(period='bad')),('MANUAL',dict(status='bad')),
                ('HTTP',dict(method='BAD')),('DNS',dict(qtype='BAD')),('APP',dict(app='nginx',field='unknown')),
                ('PING',dict(count='-1')),('TCP',{'expect-regex':'['}),('UDP',{'template':'raw','send-hex':'XX'}),
                ('SNMP',dict(version='bad')),('REDIS',dict(role='unknown'))]:
        add(t,'invalid',o,mode='config',expect={'valid':False})
    # Options with more than one protocol variant.
    for t in ('HTTP','TCP'):
        add(t,'tls',{'cert-days':'14','cert-critical-days':'3',**({'tls':'yes'} if t=='TCP' else {})},t+'-tls',expect={'vote':'ok','tls':True})
    for t in ('HTTP','TCP','UDP','SNMP'):
        for join in ('any','all'):
            if t=='HTTP': o,slot,val={},'http-fixture','ready'
            elif t=='SNMP': o,slot,val={},'snmp-text','PONG'
            else: o,slot,val={'send':'PING'},t,'PONG'
            if t=='UDP':o['template']='raw'
            o.update({'assert-match':join,'assert.1':'contains '+val,'assert.2':'not-contains '+('bad' if join=='all' else val)})
            add(t,'join.'+join,o,slot)
    for x in ('in','out','util'):
        add('SNMP','rule.'+x,dict(port='Gi0/1',value=x,warn='70',crit='90'),mode='config')
    for x in ('up','down','both'):
        add('HTTP','direction.'+x,{'json-path':'$.n','change':'10%','direction':x},mode='config')
    for k,v in [('gt','>41'),('ge','>=42'),('lt','<43'),('le','<=42'),('eq','=42'),('ne','!=41')]:
        add('HTTP','limit.'+k,{'json-path':'$.n','crit':v},mode='config')
    for join in ('and','or'):
        add('APP','limit.'+join,dict(app='nginx',crit='active>1 '+join+' waiting>2'),mode='config')
    add('DNS','negative',{'query':'qa.test','expect':'192.0.2.99'},'dns-A',expect={'vote':'fail','reason':'assert_failed'})
    add('NTP','stratum',{'max-stratum':'1'},'ntp-stratum2',expect={'vote':'fail','reason':'assert_failed'})
    for k,v in [('A','192.0.2.10'),('AAAA','2001:db8::1'),('NS','srv.qa.test'),('CNAME','srv.qa.test'),('PTR','srv.qa.test'),('TXT','ready'),('MX','10 srv.qa.test')]:
        add('DNS','answer.'+k,dict(query='qa.test',qtype=k,expect=v),'dns-'+k)
    return out

if __name__=='__main__':
    from fixtures import PAGES
    print(json.dumps([dict(id=c['id'],slot=c['slot'],mode=c['mode'],expect=c['expect'],
                           exact=PAGES.get(c['slot'],{}).get('values',{}).get(c['expect'].get('field'),c['expect'].get('value')),
                           text=config(c['type'],c['opts'],c['target']),type=c['type'],
                           valid=c['expect'].get('valid',True)) for c in build().values()]))
