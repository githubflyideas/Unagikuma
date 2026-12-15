"""Offline manifest and evidence checker. No network access or product credentials."""
import argparse
import csv
import hashlib
import io
from pathlib import Path

ROOT = Path(__file__).resolve().parent
COUNTS = dict(HTTP=40, TLS=30, DNS=30, NET=30, ICMP=20, SNMP=60, DB=40, OS=40,
              MQ=30, MAIL=25, FILE=20, CTR=20, PLUGIN=30, GROUP=25, PUSH=20)
DOC = 'https://assets.nagios.com/downloads/nagioscore/docs/nagioscore/4/en/'
MYSQL = 'https://dev.mysql.com/doc/refman/8.4/en/'
REF = dict(pg='https://www.postgresql.org/docs/current/monitoring-stats.html',
           pgrole='https://www.postgresql.org/docs/current/functions-admin.html',
           mysql=MYSQL+'server-status-variables.html', myvar=MYSQL+'server-system-variables.html',
           replica=MYSQL+'show-replica-status.html', proc='https://docs.kernel.org/filesystems/proc.html',
           redis='https://redis.io/docs/latest/commands/info/', rabbit='https://www.rabbitmq.com/docs/http-api-reference',
           kafka='https://kafka.apache.org/documentation/#basic_ops',
           docker='https://docs.docker.com/reference/api/engine/',
           smoke='https://oss.oetiker.ch/smokeping/doc/smokeping_config.en.html',
           stat='https://www.gnu.org/software/coreutils/manual/html_node/stat-invocation.html',
           plugin='https://nagios-plugins.org/doc/guidelines.html',
           depend=DOC+'dependencies.html', passive=DOC+'passivechecks.html', fresh=DOC+'freshness.html')
for key in ['age','load','disk','procs','cluster','log']:
    REF[key] = 'https://nagios-plugins.org/doc/man/check_'+('file_age' if key=='age' else key)+'.html'
STATUS = dict(O='OK', W='WARNING', C='CRITICAL', U='UNKNOWN')
HEADER = ['ID','类别','能力','前置条件和操作','独立样本','预期','参考资料']
FORM = ['ID','产品','版本','实现方式','实际状态','附加断言','证据编号']


def require(ok, message):
    if not ok:
        raise ValueError(message)


def frozen():
    ids = set()
    for name, count, digest in [
        ('CASES',936,'460e26c8b2e413e2a46cad22007c76ea582e563d'),
        ('CYCLES',297,'382008cdb3b3ff23810cde71671762eb7fa33c7c')]:
        data = (ROOT.parent/'monitorlab'/(name+'.csv')).read_bytes()
        require(hashlib.sha1(b'blob %d\0'%len(data)+data).hexdigest()==digest, 'frozen '+name+' changed')
        rows = list(csv.DictReader(io.StringIO(data.decode())))
        require(len(rows)==count, name)
        ids.update(r['ID'] for r in rows)
    return ids


def manifest():
    old = frozen()
    rows, seen = {}, set()
    for line in (ROOT/'rules.txt').read_text(encoding='utf8').splitlines():
        if line.startswith('#'):
            continue
        cat, key, rule, ref, *samples = line.split('|')
        link = 'https://www.rfc-editor.org/rfc/rfc'+ref if ref.isdigit() else REF[ref]
        require(cat in COUNTS and key and rule and len(samples)==5, line)
        for i, sample in enumerate(samples,1):
            status, value = sample.split('=',1)
            cid = f'F11.{cat}.{key}.{i:02d}'
            require(value and cid not in rows and cid not in old and (rule,value) not in seen, cid)
            seen.add((rule,value))
            rows[cid] = [cid,cat,key,rule,value,STATUS[status],link]
    for cat,n in COUNTS.items():
        require(sum(r[1]==cat for r in rows.values())==n, cat)
    return rows


def render(rows):
    buf = io.StringIO()
    out = csv.writer(buf,lineterminator='\n')
    out.writerow(HEADER)
    out.writerows(rows.values())
    return buf.getvalue().encode()


def grade(rows, data):
    seen, products, failed = set(), set(), []
    for row in data:
        require(len(row)==len(FORM), 'invalid evidence columns')
        cid, product, version, mode, status, extra, evidence = [v.strip() for v in row]
        require(cid in rows and cid not in seen, 'unknown or duplicate '+cid)
        seen.add(cid)
        if not any([product,version,mode,status,extra,evidence]):
            continue
        require(product and version and evidence and mode in ['native','plugin','script','adapter','partial','unsupported'], cid)
        products.add((product,version))
        require(len(products)==1, 'mixed products or versions')
        require(status in [*STATUS.values(),'NA'] and extra in ['yes','no','NA'],cid)
        if mode in ('unsupported','partial') or status!=rows[cid][5] or extra!='yes':
            failed.append(cid)
    require(len(seen)==len(rows),'missing rows')
    tested = sum(bool(r[1].strip()) for r in data)
    return tested-len(failed),failed,len(rows)-tested


def main():
    parser = argparse.ArgumentParser()
    group = parser.add_mutually_exclusive_group()
    group.add_argument('--template',type=Path)
    group.add_argument('--grade',type=Path)
    args = parser.parse_args()
    rows = manifest()
    require(render(rows)==(ROOT/'FUNCTIONS.csv').read_bytes(),'manifest differs from rules')
    print('V1.0 936 + 297 groups unchanged. V1.1',len(rows),'samples,',len(rows)//5,'rules')
    if args.template:
        with args.template.open('x',encoding='utf8',newline='') as f:
            w = csv.writer(f)
            w.writerow(FORM)
            w.writerows([cid]+['']*6 for cid in rows)
    if args.grade:
        with args.grade.open(encoding='utf-8-sig',newline='') as f:
            reader = csv.reader(f)
            require(next(reader)==FORM,'incorrect header')
            passed, failed, pending = grade(rows,list(reader))
        print('PASS',passed,'NOT_MET',len(failed),'UNTESTED',pending)
        print(*failed)
        return 1 if failed else 2 if pending else 0
    return 0


if __name__=='__main__':
    raise SystemExit(main())
