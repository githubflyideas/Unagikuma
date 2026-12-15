"""Read-only, ordered acceptance checks on a pre-provisioned lab instance."""
import argparse
import csv
from datetime import datetime
import fnmatch
import io
import json
from pathlib import Path
import re
import sys
import time

from cases import config, HOST, TARGET
from lab import CASES, CAT, Client, Failure, inventory, need, number

SECRETS = {'password', 'community', 'auth-pass', 'priv-pass', 'secret', 'key', 'basic', 'bearer'}
PHASES = ('normal', 'fault', 'recovered')
UDP_STOP = ('port_unreachable', '关闭隔离 UDP 监听并确认主机明确返回端口不可达')
LINK = ('assert_failed', '测试口保持管理启用，断开对端链路')
FAULTS = {
    'HTTP': ('http_status', '让相同路径返回 503'),
    'APP': ('assert_failed', '状态页返回 200 和空白正文，不能解析指标'),
    'PING': ('timeout', '测试节点停止回复 ICMP，保持监控机网络正常'),
    'TAILSCALE': ('timeout', '测试对端离线，本机守护进程正常'),
    'DOMAIN': ('expiring', '隔离注册信息源返回已过期日期'),
    'DNS': ('assert_failed', '测试权威区返回 NXDOMAIN，原期望 NXDOMAIN 时改为 NOERROR'),
    'NTP': ('assert_failed', '时间源模拟未同步，设置 LI=3'),
    'DOCKER': ('assert_failed', '仅停止测试容器，保留 Docker 服务'),
    'SERVICE': ('assert_failed', '仅停测试进程，保留管理器'),
    'SNMP': ('timeout', '测试代理静默丢弃请求，保持主机可达'),
    'MANUAL': ('assert_failed', '仅将测试记录 status 改为 down，恢复时改回 up'),
    'EXEC': ('plugin_critical', '仅将 check_lab 的 args 改为 2，恢复时改回 0'),
    'PUSH': ('timeout', '暂停测试心跳超过 period + grace，直至 hard critical'),
    **dict.fromkeys(('SYSLOG', 'SIP', 'RADIUS', 'STEAM', 'UDP'), UDP_STOP),
}
REFUSED = ('conn_refused', '停止专用测试监听，保持主机可达并明确拒绝连接')


def bad_number(cid):
    return {'gt': 41, 'ge': 41, 'lt': 43, 'le': 43, 'eq': 41, 'ne': 41}[cid.split('.')[-1]]


def bad_http(cid):
    if cid == 'HTTP.json.exists':
        return '{}'
    n = bad_number(cid) if '.num.' in cid else 41
    return json.dumps(dict(state='offline' if cid == 'HTTP.absent' else 'bad', n=n))


def fault(c):
    cid, t, o = c['id'], c['type'], c['opts']
    if cid.endswith('.tls'):
        return 'tls_error', '测试服务切换到已过期证书'
    if t == 'HTTP' and 'method' not in o and o:
        return 'assert_failed', '返回 200 和 ' + bad_http(cid)
    if t == 'REDIS' and 'field' in o:
        return 'proto_error', '让测试 INFO 返回空正文，保留 PING 正常'
    if t == 'REDIS' and 'role' in o:
        return 'assert_failed', '模拟 ROLE 返回不同角色'
    if cid == 'SNMP.v3-discovery':
        return 'proto_error', '测试代理返回空 engine ID 的 Report'
    if cid in ('SNMP.v1', 'SNMP.v2c'):
        return 'proto_error', '模拟代理返回 genErr (error-status=5)'
    if t == 'SNMP':
        if 'port' in o:
            return LINK
        if 'sensor' in o:
            return 'value_breach', '模拟该传感器升至 45°C，恢复到 30°C'
        if 'assert.1' in o:
            bad = bad_number(cid) if '.num.' in cid else ('FAIL' if cid == 'SNMP.text.ne' else 'bad')
            return 'assert_failed', '测试 OID 改为 ' + str(bad)
    if t in ('TCP', 'UDP') and ('expect' in o or 'assert.1' in o or 'send-hex' in o or 'expect-regex' in o):
        return 'assert_failed', '回显改为 bad'
    if t in ('MYSQL', 'POSTGRES') and 'query' in o:
        return 'auth_error', '让测试数据库拒绝专用只读用户登录'
    return FAULTS.get(t, REFUSED)


def plans():
    out = {}

    def add(c, failure=None, status='critical', **extra):
        cid = c['id']
        need(cid not in out, 'duplicate plan')
        reason, action = failure or fault(c)
        out[cid] = dict(c, reason=reason, action=action, status=status, **extra)

    for c in CASES.values():
        if c['mode'] != 'probe' or c['expect'].get('vote') != 'ok' or c['expect'].get('degraded'):
            continue
        t, cid, o = c['type'], c['id'], c['opts'].copy()
        if t == 'EXEC' and cid != 'EXEC.exit0':
            continue
        if t == 'SNMP':
            if 'assert.1' in o:
                o['oid'] = '1.3.6.1.4.1.32473.1.0'
            if o.get('version', '2c') in ('1', '2c'):
                o['community'] = '${secret:lab_snmp}'
            if 'sensor' in o:
                o['crit'] = '>40'
            if 'value' in o:
                limit = 80 if o['value'] == 'util' else 1000000
                o['crit'] = '>' + str(limit)
                add(dict(c, opts=o), ('value_breach', '仅提高所测方向流量，利用率取两向较大值'), limit=limit)
                continue
        if cid in ('TCP.join.any', 'UDP.join.any', 'SNMP.join.any', 'HTTP.join.any'):
            # contains X OR not-contains X is a tautology. Give the second arm a distinct operand.
            o['assert.2'] = 'contains alternate'
        if cid == 'NTP.base':
            o['max-stratum'] = '8'
        if cid == 'PING.base':
            o['fallback'] = 'off'
        if cid == 'DOMAIN.base':
            o.update(rdap='https://rdap.example.test/', **{'critical-days':'7'})
        if t == 'EXEC':
            o['args'] = '0'
        add(dict(c, opts=o), **({'limit': 40} if 'sensor' in o else {}))

    for e in CAT['udp']:
        if e['Depth'] == 'L0':
            continue
        c = CASES['UDP.keyword.' + e['Keyword']]
        opts = c['opts'].copy()
        if 'community' in opts:
            opts['community'] = '${secret:lab_snmp}'
        add(dict(c, opts=opts, expect={}), keyword=e['Keyword'])

    def special(cid, opts, failure=None, status='critical', **extra):
        t = cid.split('.')[0]
        add(dict(id=cid, type=t, target=TARGET.get(t, HOST), opts=opts, expect={}),
            failure, status, **extra)

    special('PUSH.heartbeat', dict(period='1m', grace='15s'))
    for n in ('1', '2'):
        special('COMPOSITE.need' + n, dict(members='qa-a,qa-b', need=n),
                ('assert_failed', '保持 qa-a 正常，qa-b 变 down' if n == '2' else '保持 qa-b 离线，qa-a 变 down'))
    oid = dict(community='${secret:lab_snmp}', version='2c', oid='1.3.6.1.4.1.32473.1.0')
    special('SNMP.oid.number', dict(oid, **{'expect-num': '=42'}),
            ('assert_failed', '模拟 OID 数值 42 → 41 → 42'), exact=42)
    for level in ('warn', 'crit'):
        special('SNMP.threshold.' + level, dict(oid, **{level: '>80'}),
                ('value_breach' if level == 'crit' else '', '模拟 OID 数值 40 → 90 → 40'),
                'critical' if level == 'crit' else 'degraded', limit=80)
    for direction in ('up', 'down', 'both'):
        special('SNMP.change.' + direction, dict(oid, change='20%', direction=direction),
                ('', '稳定在 100 后变为 60，再稳定在 60' if direction == 'down' else
                 '稳定在 100 后变为 140，再稳定在 140'), 'degraded', change=direction)
    return out


PLANS = plans()


def template(p):
    return config(p['type'], p['opts'], p['target']).splitlines()[-1] + ' mute=yes'


def listing(pattern='*'):
    out = io.StringIO()
    writer = csv.writer(out, lineterminator='\n')
    writer.writerow(['ID', '示例配置（单条替换）', '正常', '故障操作（仅测试环境）', '异常', '原因', '恢复'])
    for cid, p in PLANS.items():
        if fnmatch.fnmatchcase(cid, pattern):
            writer.writerow([cid, template(p), 'hard ok', p['action'], 'hard ' + p['status'],
                             p['reason'], '撤销故障，等待新的 hard ok'])
    return out.getvalue()


def verify_metrics(p, row, faulted):
    want = p['expect']
    m = row.get('metrics') or {}
    if not faulted:
        if 'field' in want:
            v = m.get('app.' + want['field'])
            need(number(v) and v == m.get('value'), 'wrong application field/value')
            need((m.get('value.counter') == 1) == want['counter'], 'wrong counter type')
        if 'value' in want or 'exact' in p:
            need(m.get('value') == p.get('exact', want.get('value')), 'wrong sample')
        if 'metric' in want:
            need(number(m.get(want['metric'])), 'missing metric')
        if 'http' in want:
            need(m.get('http.status') == want['http'], 'wrong HTTP response')
        if want.get('tls'):
            need((row.get('tls') or {}).get('version'), 'no handshake')
    if p['type'] == 'SNMP' and 'sensor' in p['opts']:
        need(number(m.get('value')) and m.get('value') == m.get('value.current'), 'wrong sensor reading')
    if p['type'] == 'SNMP' and 'port' in p['opts']:
        need(m.get('if.admin') == 1, 'port must be administratively up')
        need(m.get('if.oper') == (2 if faulted and 'limit' not in p else 1), 'wrong link state')
        if 'limit' in p:
            need(all(number(m.get(k)) for k in ('if.in_octets', 'if.out_octets')), 'missing port counters')
            if p['opts']['value'] == 'util':
                need(number(m.get('if.speed_bps')) and m['if.speed_bps'] > 0, 'missing port speed')
    if 'limit' in p or 'change' in p:
        v = m.get('value.current')
        need(number(v), 'no computed sample')
        if 'change' in p:
            ref = m.get('value.ref')
            need(number(ref) and ref > 0, 'no baseline')
            delta = (v - ref) / ref
            direction = p['change']
            breached = abs(delta) > .2 and (direction == 'both' or (delta > 0) == (direction == 'up'))
        else:
            breached = v > p['limit']
        need(breached == faulted, 'value does not explain status')


class Session:
    def __init__(self, plan, name):
        self.plan = plan
        self.name = name
        self.identity = self.last = None
        self.results = []

    def accept(self, data):
        p, row, opts = self.plan, data['row'], data['opts']
        need(row['name'] == self.name and row['written_type'] == p['type'] and
             row['disabled'] is False, 'wrong or disabled monitor')
        if 'keyword' in p:
            need(row.get('keyword') == p['keyword'] and not opts.get('template'), 'wrong UDP keyword/template')
        editable = {'MANUAL': 'status', 'EXEC': 'args'}.get(p['type'])
        if p['type'] == 'EXEC':
            need(row['target'] == 'check_lab', 'expected check_lab')
        for k, v in p['opts'].items():
            if k == editable:
                continue
            if k in ('send', 'send-hex') and opts.get(k) == '***':
                # Read-only API callers cannot see payloads (internal/server/redact.go).
                continue
            if k in SECRETS or k in ('port', 'sensor', 'user', 'rdap', 'oid'):
                need(opts.get(k), 'missing binding ' + k)
            else:
                need(opts.get(k) == v, 'wrong option ' + k)
        identity = (row['id'], row['target'], {k: v for k, v in opts.items() if k != editable})
        first = self.identity is None
        if first:
            self.identity = identity
        need(identity == self.identity, 'monitor changed during test')
        if not row['last_check']:
            return False
        try:
            stamp = datetime.fromisoformat(row['last_check'].replace('Z', '+00:00'))
            need(stamp.tzinfo, 'missing timezone')
        except ValueError:
            raise Failure('invalid check time') from None
        if self.last and stamp <= self.last:
            return False
        self.last = stamp
        if first or row['state_type'] != 'hard' or {'partial', 'held'}.intersection(row['flags']):
            return False
        i = len(self.results)
        bad = i == 1
        if row['status'] != (p['status'] if bad else 'ok'):
            return False
        if editable:
            normal, faulted = ('up', 'down') if editable == 'status' else ('0', '2')
            need(opts.get(editable) == (faulted if bad else normal), 'unexpected test input')
        if bad and p['reason']:
            need(row.get('reason') == p['reason'], 'unrelated failure, expected ' + p['reason'])
        if ('limit' in p or 'change' in p) and 'value.current' not in (row.get('metrics') or {}):
            return False  # first counter or reset, no usable rate yet
        if 'change' in p and not (row.get('metrics') or {}).get('value.ref'):
            return False
        verify_metrics(p, row, bad)
        result = dict(phase=PHASES[i], checked=stamp.isoformat(), status=row['status'],
                      reason=p['reason'] if bad else '')
        for k in ('value', 'value.current', 'value.ref', 'if.oper', 'if.admin'):
            v = (row.get('metrics') or {}).get(k)
            if number(v):
                result[k] = v
        self.results.append(result)
        return True


def watch(client, session, timeout):
    for phase, hint in zip(PHASES, ('等待下一次正常采样', session.plan['action'], '恢复正常输入并保持稳定')):
        print(phase, hint, flush=True)
        end = time.monotonic() + timeout
        while time.monotonic() < end:
            if session.accept(client.call('monitors/' + session.name)):
                print('PASS', session.results[-1], flush=True)
                break
            time.sleep(2)
        else:
            raise Failure('timed out at ' + phase)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=['list', 'watch'])
    parser.add_argument('case', nargs='?', default='*')
    parser.add_argument('--monitor')
    parser.add_argument('--timeout', type=int, default=600, help='seconds per phase')
    parser.add_argument('--report', type=Path)
    parser.add_argument('--confirm-lab', action='store_true')
    args = parser.parse_args()
    if args.action == 'list':
        need(any(fnmatch.fnmatchcase(k, args.case) for k in PLANS), 'no matching plans')
        print(listing(args.case), end='')
        return
    need(args.confirm_lab and args.case in PLANS, 'select one ID and use --confirm-lab')
    need(re.fullmatch(r'[A-Za-z0-9_-][A-Za-z0-9_.-]*', args.monitor or ''), 'invalid monitor name')
    need(args.timeout > 0 and args.report, 'provide --report and a positive timeout')
    session = Session(PLANS[args.case], args.monitor)
    with args.report.open('x', encoding='utf8') as out:
        try:
            client = Client()
            inventory(client)
            watch(client, session, args.timeout)
        finally:
            json.dump(dict(id=args.case, passed=len(session.results) == 3, steps=session.results), out, indent=2)


if __name__ == '__main__':
    try:
        main()
    except Exception as exc:
        print('STOP', str(exc) if isinstance(exc, Failure) else type(exc).__name__, file=sys.stderr)
        sys.exit(1)
