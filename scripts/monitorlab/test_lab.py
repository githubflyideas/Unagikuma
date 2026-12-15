"""No network: check generated coverage, API request shapes and failure accounting."""
import io
import json
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path
from types import SimpleNamespace
from lab import CASES, CAT, PROFILES, OAS, API, Failure, run_one, assess, execute, inventory

class Fake:
    def __init__(self):
        self.calls=[]
    def call(self,path,payload=None):
        self.calls.append((path,payload))
        if path=='app_profiles':return {'items':PROFILES}
        if path=='monitor_options':return CAT['options']
        if path=='config/validate':return {'diagnostics':[]}
        if path.startswith('monitors/'):
            return {'row':{'name':'qa','written_type':'COMPOSITE','status':'critical','state_type':'hard','disabled':False},
                    'opts':{'members':'qa-a,qa-b','need':'2'}}
        return dict(vote='ok',reason='ok',depth='L3',degraded=False,latency_ms=1,detail='sensitive',
                    metrics={'value':42,'app.active':42},evidence={'response_hex':'not for reports'})

class TestLab(unittest.TestCase):
    def test_coverage(self):
        self.assertEqual(set(CAT['options']),{c['type'] for c in CASES.values() if c['mode']!='config'})
        for t,keys in CAT['options'].items():
            for key in keys:
                c=CASES[t+'.opt.'+key]
                self.assertIn(key,c['opts'])
        for p in PROFILES:
            for f in p['fields']:
                key=('REDIS' if p['id']=='redis' else 'APP')+'.'+p['id']+'.'+f['key']
                self.assertEqual(CASES[key]['opts']['field'],f['key'])

    def test_api(self):
        client=Fake()
        with redirect_stdout(io.StringIO()):inventory(client)
        run_one(client,CASES['APP.nginx.active'],{'target':'http://lab.test/nginx_status'})
        path,body=client.calls[-1]
        self.assertEqual(path,'probe')
        spec=OAS['components']['schemas']['recordReq']
        self.assertEqual(set(body),set(spec['required']))
        self.assertEqual(set(body['record']),set(spec['properties']['record']['required']))
        run_one(client,CASES['PUSH.opt.period'],{})
        self.assertEqual(client.calls[-1][0],'config/validate')
        run_one(client,CASES['COMPOSITE.both-required'],{'target':'qa'})
        self.assertEqual(client.calls[-1][0],'monitors/qa')
        for path,body in client.calls:
            path='monitors/{name}' if path.startswith('monitors/') else path
            self.assertIn('post' if body else 'get',OAS['paths'][API+path])

    def test_no_false_pass(self):
        for mod in [dict(vote='abstain'),dict(metrics={}),dict(metrics={'value':42,'app.active':41}),
                    dict(metrics={'value':float('nan')}),dict(latency_ms=-1)]:
            d=Fake().call('probe')
            d.update(mod)
            with self.assertRaises(Failure):assess(d,CASES['APP.nginx.active']['expect'])
        with self.assertRaises(Failure):run_one(Fake(),CASES['HTTP.method.DELETE'],{'target':'https://lab.test'})
        with self.assertRaises(Failure):run_one(Fake(),CASES['SFTP.password'],{'target':'lab','opts':{'password':'clear'}})

    def test_reporting(self):
        with tempfile.TemporaryDirectory() as tmp, redirect_stdout(io.StringIO()):
            args=SimpleNamespace(action='probe',match='APP.nginx.active',report=Path(tmp)/'out.json')
            self.assertEqual(execute(args,Fake(),{}),2)
            self.assertEqual(json.loads(args.report.read_text())['counts'],{'SKIP':1})
            args.report=Path(tmp)/'run.json'
            self.assertEqual(execute(args,Fake(),{'nginx':{'target':'lab'}}),0)
            for value in ('sensitive','response_hex','target'):
                self.assertNotIn(value,args.report.read_text())

if __name__=='__main__':
    unittest.main()
