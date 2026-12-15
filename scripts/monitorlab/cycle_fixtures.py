"""Drive only the loopback responders owned by this subprocess via stdin."""
import json
import socketserver
import sys
import threading
from cases import config
from cycles import PLANS, bad_http, bad_number
from fixtures import PAGES, serving


# Small fixed test responder for GET / GETNEXT (RFC 3416, 2863 and 3433).
def tlv(tag, data):
    n = len(data)
    length = bytes([n]) if n < 128 else b'\x82' + n.to_bytes(2, 'big')
    return bytes([tag]) + length + data


def parts(data):
    while data:
        tag, n = data[:2]
        data = data[2:]
        if n >= 128:
            count = n - 128
            if not 1 <= count <= 2:
                raise ValueError
            n = int.from_bytes(data[:count], 'big')
            data = data[count:]
        if n > len(data):
            raise ValueError
        yield tag, data[:n]
        data = data[n:]


def snmp_reply(data, cid, bad):
    [(tag, msg)] = parts(data)
    if cid == 'SNMP.v3-discovery':
        (_, version), (_, hdr), _, _ = parts(msg)
        if version != b'\x03':
            raise ValueError
        (_, mid), _, _, _ = parts(hdr)
        engine = b'' if bad else bytes.fromhex('80007ed903010203040506')
        zero, empty = tlv(2, b'\0'), tlv(4, b'')
        header = tlv(48, tlv(2, mid) + tlv(2, b'\x7f\xff') + tlv(4, b'\0') + tlv(2, version))
        usm = tlv(4, tlv(48, tlv(4, engine) + zero * 2 + empty * 3))
        # USM unknownEngineIDs Report (RFC 3414).
        vb = tlv(48, tlv(6, bytes.fromhex('2b060106030f01010400')) + tlv(65, b'\x01'))
        report = tlv(168, tlv(2, mid) + zero * 2 + tlv(48, vb))
        return tlv(48, tlv(2, version) + header + usm + tlv(48, tlv(4, engine) + empty + report))
    (_, version), (_, community), (op, pdu) = parts(msg)
    if tag != 48 or community != b'lab' or op not in (160, 161):
        raise ValueError
    (_, rid), _, _, (_, bindings) = parts(pdu)
    if version != (b'\0' if cid == 'SNMP.v1' else b'\1'):
        raise ValueError
    error = 5 if bad and cid in ('SNMP.v1', 'SNMP.v2c') else 0
    answer = b''
    for _, pair in parts(bindings):
        (_, oid), _ = parts(pair)
        value = 42
        kind = 2
        if op == 161:
            oid += b'\x01'
            value = b'Gi0/1' if '.port.' in cid else b'Inlet'
        elif '.port.' in cid:
            if oid.startswith(bytes.fromhex('2b060102011f010101')):
                value = {1: b'Gi0/1', 6: 70, 10: 80, 15: 1000}[oid[-2]]
                if oid[-2] in (6, 10):
                    kind = 70  # Counter64
            else:
                value = {2: b'Gi0/1', 5: 1000, 7: 1, 8: 2 if bad else 1, 10: 70, 16: 80}[oid[-2]]
        elif '.sensor.' in cid:
            value = 45 if bad else 30
            if cid.endswith('entity'):
                value = {1: 8, 2: 9, 3: 1, 4: value * 10}[oid[-2]]
        elif '.num.' in cid:
            value = bad_number(cid) if bad else 42
        elif 'assert.1' in PLANS[cid]['opts']:
            value = (b'FAIL' if cid.endswith('text.ne') else b'bad') if bad else b'PONG'
        elif bad:
            value = 41
        encoded = tlv(4, value) if isinstance(value, bytes) else tlv(kind, value.to_bytes(1 + value.bit_length() // 8, 'big'))
        answer += tlv(48, tlv(6, oid) + encoded)
    reply = tlv(2, rid) + tlv(2, bytes([error])) + tlv(2, b'\0') + tlv(48, answer)
    return tlv(48, tlv(2, version) + tlv(4, community) + tlv(162, reply))


class Agent(socketserver.BaseRequestHandler):
    def handle(self):
        data, sock = self.request
        try:
            reply = snmp_reply(data, self.server.case, self.server.fault)
        except (KeyError, ValueError, IndexError, AttributeError):
            return
        sock.sendto(reply, self.client_address)


def vectors(slots, agent):
    for cid, p in PLANS.items():
        t, slot, opts = p['type'], p.get('slot'), p['opts'].copy()
        exact = PAGES.get(slot, {}).get('values', {}).get(opts.get('field'), p['expect'].get('value'))
        if t == 'SNMP' and (cid in ('SNMP.v1', 'SNMP.v2c', 'SNMP.v3-discovery', 'SNMP.oid.number', 'SNMP.port.state')
                            or 'assert.1' in opts or 'sensor' in opts):
            if cid != 'SNMP.v3-discovery':
                opts['community'] = 'lab'
            target = '127.0.0.1:' + str(agent.server_address[1])
            if '.num.' in cid or cid == 'SNMP.oid.number':
                exact = 42
            if 'sensor' in opts:
                exact = 30
        elif slot in slots and t in ('HTTP', 'APP', 'DNS', 'REDIS', 'UDP', 'TCP', 'NTP'):
            if cid == 'TCP.base' or 'keyword' in p:
                continue
            target = slots[slot]['target']
        else:
            continue
        yield dict(id=cid, target=target, text=config(t, opts, p['target']), exact=exact,
                   reason=p['reason'], field=p['expect'].get('field'), counter=p['expect'].get('counter'))


def set_phase(servers, agent, cid, bad):
    agent.case, agent.fault = cid, bad
    for srv in servers.values():
        srv.fault = None
    if bad:
        p = PLANS[cid]
        if p['type'] in ('APP', 'HTTP'):
            servers['web'].fault = (503 if p['reason'] == 'http_status' else 200,
                                    b'' if p['type'] == 'APP' else bad_http(cid).encode())
        elif p['type'] != 'SNMP':
            servers['dns' if p['type'] == 'DNS' else p['slot']].fault = b'bad'


def interactive(rows, servers, agent, cid):
    row = next((r for r in rows if r['id'] == cid), None)
    if not row:
        raise SystemExit('No loopback fixture for this ID')
    p = PLANS[cid]
    set_phase(servers, agent, cid, False)
    if 'community' in p['opts']:
        print('仅用于回环模拟代理。请在隔离实例设置 lab_snmp 为 lab。')
    print(config(p['type'], p['opts'], row['target']).splitlines()[-1] + ' mute=yes')
    input('正常样本。watch 确认 normal PASS 后回车切换到故障。')
    set_phase(servers, agent, cid, True)
    input('故障样本。watch 确认 fault PASS 后回车恢复。')
    set_phase(servers, agent, cid, False)
    input('已恢复。确认 recovered PASS 后先移除这条临时监控，再回车退出。')


def main():
    servers = {}
    with serving(servers) as slots, socketserver.UDPServer(('127.0.0.1', 0), Agent) as agent:
        threading.Thread(target=agent.serve_forever, daemon=True).start()
        try:
            rows = list(vectors(slots, agent))
            if sys.argv[1:] == ['--list']:
                print(*[r['id'] for r in rows], sep='\n')
            elif len(sys.argv) == 3 and sys.argv[1] == '--serve':
                interactive(rows, servers, agent, sys.argv[2])
            elif not sys.argv[1:]:
                print(json.dumps(rows), flush=True)
                for line in sys.stdin:
                    cid, phase = line.split()
                    set_phase(servers, agent, cid, phase == 'fault')
                    print('ready', flush=True)
            else:
                raise SystemExit('use --list or --serve CASE_ID')
        finally:
            agent.shutdown()


if __name__ == '__main__':
    main()
