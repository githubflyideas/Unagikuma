"""Guard coverage, monitor identity and observation order without live credentials."""
import csv
import io
import unittest
import contextlib
import json
import tempfile
from unittest.mock import patch
from pathlib import Path
from lab import API, CAT, OAS, PROFILES, Failure
from cycles import PLANS, Session, listing, main, template


def sample(at, status='ok', reason='', **changes):
    row = dict(name='qa', id=7, written_type='APP', disabled=False, target='private',
               status=status, state_type='hard', flags=[], reason=reason,
               last_check='2026-01-01T00:00:%02dZ' % at,
               metrics={'value': 11, 'app.active': 11})
    row.update(changes)
    return {'row': row, 'opts': {'app': 'nginx', 'field': 'active'}}


class TestCycles(unittest.TestCase):
    def setUp(self):
        self.s = Session(PLANS['APP.nginx.active'], 'qa')

    def test_inventory(self):
        self.assertEqual(set(CAT['options']), {p['type'] for p in PLANS.values()})
        for p in PROFILES:
            for field in p['fields']:
                typ = 'REDIS' if p['id'] == 'redis' else 'APP'
                self.assertIn('.'.join((typ, p['id'], field['key'])), PLANS)
        for q in 'A AAAA CNAME MX NS TXT SOA PTR SRV CAA'.split():
            self.assertIn('DNS.' + q, PLANS)
        for e in CAT['udp']:
            self.assertEqual('UDP.keyword.' + e['Keyword'] in PLANS, e['Depth'] != 'L0')
        self.assertIn('get', OAS['paths'][API + 'monitors/{name}'])
        self.assertEqual(len(PLANS), len(list(csv.DictReader(io.StringIO(listing())))))
        self.assertEqual(Path('CYCLES.csv').read_bytes(), listing().encode())
        for plan in PLANS.values():
            self.assertIn('mute=yes', template(plan))

    def test_transition(self):
        # First response is only a watermark, never proof of a fresh check.
        self.assertFalse(self.s.accept(sample(0)))
        self.assertFalse(self.s.accept(sample(0)))
        self.assertTrue(self.s.accept(sample(1)))
        self.assertFalse(self.s.accept(sample(2, 'critical', 'assert_failed', state_type='soft')))
        self.assertFalse(self.s.accept(sample(3, 'critical', 'assert_failed', flags=['held'])))
        self.assertTrue(self.s.accept(sample(4, 'critical', 'assert_failed', metrics={})))
        self.assertFalse(self.s.accept(sample(4)))
        self.assertTrue(self.s.accept(sample(5)))
        self.assertEqual(len(self.s.results), 3)
        self.assertNotIn('private', str(self.s.results))

    def test_watch_report(self):
        class ReadOnly:
            def __init__(self, rows):
                self.rows = iter(rows)

            def call(self, path):
                if path == 'monitor_options':
                    return CAT['options']
                if path == 'app_profiles':
                    return {'items': PROFILES}
                if path != 'monitors/qa':
                    raise AssertionError(path)
                return next(self.rows)

        for reason, passed in [('assert_failed', True), ('timeout', False)]:
            rows = [sample(0), sample(1), sample(2, 'critical', reason, metrics={}), sample(3)]
            with tempfile.TemporaryDirectory() as folder:
                report = Path(folder) / 'cycle.report.json'
                argv = ['cycles.py', 'watch', 'APP.nginx.active', '--monitor', 'qa',
                        '--confirm-lab', '--report', str(report)]
                with patch('sys.argv', argv), patch('cycles.Client', return_value=ReadOnly(rows)), \
                        patch('cycles.time.sleep'), contextlib.redirect_stdout(io.StringIO()):
                    if passed:
                        main()
                    else:
                        with self.assertRaises(Failure):
                            main()
                    with self.assertRaises(FileExistsError):
                        main()
                data = json.loads(report.read_text())
                self.assertEqual(data['passed'], passed)
                self.assertEqual(len(data['steps']), 3 if passed else 1)
                self.assertNotIn('private', report.read_text())

    def test_read_only_redaction(self):
        plan = PLANS['TCP.echo.plain']
        s = Session(plan, 'qa')
        def reply(i, payload):
            return dict(sample(i, written_type='TCP'), opts=dict(plan['opts'], send=payload))
        s.accept(reply(0, '***'))
        self.assertTrue(s.accept(reply(1, '***')))
        with self.assertRaises(Failure):
            s.accept(reply(2, 'bad'))

    def test_wrong_failure(self):
        self.s.accept(sample(0))
        self.s.accept(sample(1))
        with self.assertRaises(Failure):
            self.s.accept(sample(2, 'critical', 'timeout'))

    def test_identity(self):
        for changes in [dict(id=8), dict(target='other'), dict(disabled=True),
                        dict(written_type='HTTP'), dict(name='other'), dict(last_check='invalid'),
                        dict(metrics={'app.active': 12, 'value': 11})]:
            s = Session(PLANS['APP.nginx.active'], 'qa')
            s.accept(sample(0))
            with self.assertRaises(Failure):
                s.accept(sample(1, **changes))
        with self.assertRaises(Failure):
            self.s.accept(dict(sample(0), opts={'app': 'nginx', 'field': 'waiting'}))

    def test_wrong_rate(self):
        p = PLANS['SNMP.port.in']
        s = Session(p, 'qa')
        def port(at, current):
            data = sample(at, written_type='SNMP', metrics={'if.in_octets': 100, 'if.out_octets': 10,
                          'if.admin': 1, 'if.oper': 1, 'value.current': current})
            data['opts'] = p['opts']
            return data
        s.accept(port(0, 10))
        self.assertTrue(s.accept(port(1, 10)))
        with self.assertRaises(Failure):
            s.accept(dict(port(2, 10), row=dict(port(2, 10)['row'], status='critical', reason='value_breach')))


if __name__ == '__main__':
    unittest.main()
