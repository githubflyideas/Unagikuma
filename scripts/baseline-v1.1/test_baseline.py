import unittest
import baseline as b


class Checks(unittest.TestCase):
    def setUp(self):
        self.rows = b.manifest()
        self.data = [[cid,'lab','v1','native',r[5],'yes','sample-'+cid] for cid,r in self.rows.items()]

    def test_snapshot(self):
        self.assertEqual(b.render(self.rows),(b.ROOT/'FUNCTIONS.csv').read_bytes())
        self.assertEqual(len(self.rows),460)
        self.assertEqual(len({(r[1],r[2]) for r in self.rows.values()}),92)

    def test_all(self):
        self.assertEqual(b.grade(self.rows,self.data),(460,[],0))

    def test_pending(self):
        self.assertEqual(b.grade(self.rows,[[k]+['']*6 for k in self.rows]),(0,[],460))

    def test_incomplete(self):
        for column,value in [(0,'wrong'),(1,'other'),(2,'v2'),(6,'')]:
            data=[r[:] for r in self.data]
            data[1][column]=value
            with self.assertRaises(ValueError):
                b.grade(self.rows,data)
        for data in [self.data[:-1],self.data+[self.data[0]]]:
            with self.assertRaises(ValueError):
                b.grade(self.rows,data)

    def test_not_met(self):
        self.data[0][3]='partial'
        self.data[1][3]='unsupported'
        self.data[2][4]='NA'
        self.data[3][5]='no'
        self.assertEqual(b.grade(self.rows,self.data),(456,[r[0] for r in self.data[:4]],0))
