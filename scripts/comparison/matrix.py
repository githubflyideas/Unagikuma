"""Export one independent comparison sheet per product. Python 3.10+, offline."""
import argparse
import csv
import hashlib
import io
from pathlib import Path

ROOT = Path(__file__).resolve().parent
SOURCES = [
    ('F10','monitorlab/CASES.csv',936,'460e26c8b2e413e2a46cad22007c76ea582e563d'),
    ('B10','monitorlab/CYCLES.csv',297,'382008cdb3b3ff23810cde71671762eb7fa33c7c'),
    ('F11','baseline-v1.1/FUNCTIONS.csv',460,'8512ac78b6841edbb8a7172d627f4c4e0b2a6ceb'),
]
PRODUCTS = 'unagikuma uptime-kuma nagios zabbix gatus checkmate nightingale prometheus'.split()
FIELDS = ['产品','清单','原始ID','类别','阶段','输入与操作','验收要求','参考或说明','核查入口（待验证）',
          '版本','采集组件','判断组件','实现方式','实际结果','附加断言','证据编号','结论']


def source():
    for label,path,n,digest in SOURCES:
        data = (ROOT.parent/path).read_bytes()
        if hashlib.sha1(b'blob %d\0'%len(data)+data).hexdigest()!=digest:
            raise ValueError('source changed: '+path)
        rows = list(csv.reader(io.StringIO(data.decode())))[1:]
        if len(rows)!=n or len({r[0] for r in rows})!=n:
            raise ValueError(path)
        for row in rows:
            cid = row[0]
            if label=='F10':
                _,cat,phase,api,slot,action,want,note = row
                note = ' '.join([api,slot,note])
            elif label=='B10':
                _,spec,normal,fault,status,reason,recovery = row
                cat,phase = cid.split('.')[0],'cycle'
                action = spec+' → '+fault+' → '+recovery
                want = normal+' → '+status+' '+reason+' → hard ok'
                note = '同一目标，三个新样本，核对 CYCLES.md'
            else:
                _,cat,key,rule,sample,want,note = row
                phase,action = 'functional',rule+' / '+sample
            yield [label,cid,cat,phase,action,want,note]


def route(product,cat):
    if product=='gatus':
        if cat=='PUSH':
            return 'external-endpoints，检查时效和鉴别'
        if cat in 'HTTP TLS NET TCP UDP ICMP PING DNS SSH MAIL SMTP DOMAIN GRPC WEBSOCKET'.split():
            return 'endpoints + conditions，逐项核对协议与断言'
        return '核对专用 endpoint 或上游状态接口，缺口单列'
    if product=='checkmate':
        if cat in ('DOCKER','CTR'):
            return 'Docker monitor，区分直连与 Capture'
        if cat=='OS':
            return 'Capture + Infrastructure，核对实际字段'
        return '核对 Uptime 类型和可用断言，缺口单列'
    if product in ('nightingale','prometheus'):
        collector = '核对应用专用采集器'
        if cat in 'HTTP TLS TCP ICMP PING DNS GRPC'.split():
            collector='blackbox_exporter'
        elif cat=='SNMP':
            collector='snmp_exporter + MIB'
        elif cat=='OS':
            collector='node_exporter'
        elif cat in ('CTR','DOCKER'):
            collector='cAdvisor 或容器采集器'
        elif cat in ('GROUP','COMPOSITE'):
            collector='多目标时序'
        if product=='nightingale':
            return collector+' → Prometheus 数据源 → 夜莺规则，另测 Categraf'
        return collector+' → Prometheus 规则，通知另测 Alertmanager'
    return {'unagikuma':'monitorlab 与原始配置','uptime-kuma':'监控类型与断言编辑器',
            'nagios':'Core service + check_command，记录插件版本',
            'zabbix':'Item + Trigger，记录模板和 Agent 版本'}[product]


def export(folder, products):
    rows = list(source())
    folder.mkdir(parents=True,exist_ok=False)
    for product in products:
        with (folder/(product+'.csv')).open('x',encoding='utf-8-sig',newline='') as f:
            writer = csv.writer(f)
            writer.writerow(FIELDS)
            for row in rows:
                writer.writerow([product,*row,route(product,row[2]),*['']*7,'未验证'])
    print(len(products),'sheets x',len(rows),'rows')


if __name__=='__main__':
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument('folder',type=Path)
    cli.add_argument('--product',choices=PRODUCTS)
    args = cli.parse_args()
    export(args.folder,[args.product] if args.product else PRODUCTS)
