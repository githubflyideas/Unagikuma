import csv
import tempfile
import unittest
from pathlib import Path
import matrix


class TestExport(unittest.TestCase):
    def test_all(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)/'out'
            matrix.export(folder,matrix.PRODUCTS)
            self.assertEqual(len(list(folder.glob('*.csv'))),8)
            for p in matrix.PRODUCTS:
                with (folder/(p+'.csv')).open(encoding='utf-8-sig',newline='') as f:
                    header,*rows = csv.reader(f)
                self.assertEqual(header,matrix.FIELDS)
                self.assertEqual(len(rows),1693)
                self.assertEqual(len({(r[1],r[2]) for r in rows}),1693)
                self.assertTrue(all(len(r)==len(header) and r[0]==p and r[-1]=='未验证'
                                    and all(r[5:7]) and not any(r[9:-1]) for r in rows))
            with self.assertRaises(FileExistsError):
                matrix.export(folder,matrix.PRODUCTS)
