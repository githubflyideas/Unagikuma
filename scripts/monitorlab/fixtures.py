"""Loopback-only fixtures. No user content, authentication or outbound requests."""
import json
import socketserver
import threading
from contextlib import ExitStack, contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import struct
from cases import PROFILES, RCODES

def pages():
    result = {}
    for p in PROFILES:
        lines, values = {}, {}
        for i,f in enumerate(p['fields'],11):
            name = f['key']
            if p['id']=='nginx':
                values[name]=i
            elif p['reader']=='text':
                lines[f['line']+':']=i
                values[name]=i
            else:
                labels = ','.join(k+'="'+v+'"' for k,v in f.get('labels',{}).items())
                metric = f['metric']+('{'+labels+'}' if labels else '')
                num=lines.setdefault(metric,i)
                values[name]=1 if f.get('agg')=='count' else num
        body=''.join('%s %s\r\n'%row for row in lines.items())
        if p['id']=='nginx':
            body='Active connections: 11\nserver accepts handled requests\n 12 13 14\nReading: 15 Writing: 16 Waiting: 17\n'
        result[p['id']]=dict(body=body,values=values)
    result['metrics']=dict(body='# TYPE qa_value gauge\nqa_value{site="lab"} 42\n',values={})
    result['http-fixture']=dict(body='{"state":"ready","n":42}',values={})
    return result

PAGES=pages()

class HTTP(BaseHTTPRequestHandler):
    def reply(self):
        key=self.path.strip('/')
        if key not in PAGES or key=='redis':
            self.send_error(404)
            return
        body=PAGES[key]['body'].encode()
        status = 200
        fault = getattr(self.server, 'fault', None)
        if fault:
            status, body = fault
        self.send_response(status)
        self.send_header('Content-Length',str(len(body)))
        self.end_headers()
        if self.command!='HEAD':
            self.wfile.write(body)
    do_GET=do_HEAD=do_OPTIONS=do_POST=do_PUT=do_PATCH=do_DELETE=reply

# A closed test zone, no recursive resolution. RFC 1035, 2782, 3596, 8659.
class DNS(socketserver.DatagramRequestHandler):
    def handle(self):
        q=self.rfile.read()
        if len(q)<17:return
        alias=b'\x03srv\x02qa\x04test\x00'
        typ=int.from_bytes(q[-4:-2],'big')
        record={1:b'\xc0\x00\x02\x0a',28:bytes.fromhex('20010db8000000000000000000000001'),
                2:alias,5:alias,12:alias,15:b'\0\x0a'+alias,16:b'\x05ready',
                6:alias+alias+struct.pack('!IIIII',10,60,30,3600,60),
                33:struct.pack('!HHH',1,2,443)+alias,257:b'\0\x05issueca.test'}.get(typ)
        if not record:return
        code=next((i for i,s in enumerate(RCODES) if q[13:].startswith(s.lower().encode()+b'\x04test')),0)
        if getattr(self.server, 'fault', None):
            code = 0 if code == 3 else 3
        header=q[:2]+struct.pack('!HHHHH',0x8500+code,1,int(not code),0,0)
        answer=b'\xc0\x0c'+q[-4:]+struct.pack('!IH',30,len(record))+record
        self.wfile.write(header+q[12:]+(b'' if code else answer))

class Clock(socketserver.DatagramRequestHandler):
    def handle(self):
        q=self.rfile.read()
        if len(q)==48:
            self.wfile.write(bytes([228 if getattr(self.server, 'fault', None) else 36, 2])+bytes(22)+q[40:]*3)

class Echo(socketserver.BaseRequestHandler):
    def handle(self):
        self.request.settimeout(3)
        data=self.request.makefile('rb').read(4)
        if data==b'PING':
            self.request.sendall(getattr(self.server, 'fault', None) or b'PONG')

class Datagram(socketserver.DatagramRequestHandler):
    def handle(self):
        if self.rfile.read()==b'PING':
            self.wfile.write(getattr(self.server, 'fault', None) or b'PONG')

class Redis(socketserver.StreamRequestHandler):
    timeout=3
    def handle(self):
        for cmd in (b'PING',b'INFO'):
            if self.rfile.readline(64)!=b'*1\r\n' or self.rfile.readline(64)!=b'$4\r\n':
                return
            if self.rfile.readline(64)!=cmd+b'\r\n':
                return
            body=PAGES['redis']['body'].encode()
            if getattr(self.server, 'fault', None):
                body = b''
            self.wfile.write(b'+PONG\r\n' if cmd==b'PING' else b'$%d\r\n'%len(body)+body+b'\r\n')

@contextmanager
def serving(servers=None):
    with ExitStack() as stack:
        slots={}
        for cls,handler,slot in [(ThreadingHTTPServer,HTTP,'web'),(socketserver.ThreadingTCPServer,Echo,'TCP'),
                                 (socketserver.UDPServer,DNS,'dns'),(socketserver.UDPServer,Clock,'NTP'),
                                 (socketserver.UDPServer,Datagram,'UDP'),(socketserver.ThreadingTCPServer,Redis,'redis')]:
            srv=stack.enter_context(cls(('127.0.0.1',0),handler))
            if servers is not None:
                servers[slot] = srv
            threading.Thread(target=srv.serve_forever,args=(0.1,),daemon=True).start()
            stack.callback(srv.shutdown)
            slots[slot]={'target':'127.0.0.1:'+str(srv.server_address[1])}
        web='http://'+slots.pop('web')['target']
        for k in PAGES:
            if k!='redis':
                slots[k]={'target':web+'/'+k}
        dns=slots.pop('dns')
        for t in 'A AAAA CNAME MX NS TXT SOA PTR SRV CAA'.split():
            slots['dns-'+t]=dns
        for rc in RCODES:
            slots['rcode-'+rc]=dns
        slots['ntp-stratum2']=slots['NTP']
        yield slots

if __name__=='__main__':
    with serving() as slots:
        print(json.dumps(slots),flush=True)
        try: threading.Event().wait()
        except KeyboardInterrupt: pass
