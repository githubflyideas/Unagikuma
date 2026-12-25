// Problems of one machine are one entry of a list.

// Two problems that are over belong together when they began within this
// time of each other: the machine failed once, not twice.
const TOGETHER = 2 * 60 * 1000;

// byMachine turns a list of problems into entries, in the order of the
// list: {inc} for one that stands alone, {machine, items} for two or more
// services of a machine. machines is what the API says about them.
export function byMachine(items, machines) {
  const of = new Map();
  for (const m of machines || []) for (const n of m.monitors) of.set(n, m);
  const out = [], open = new Map(), past = new Map();
  for (const inc of items) {
    const machine = inc.system ? null : of.get(inc.monitor);
    if (!machine) { out.push({ inc }); continue; }
    const key = machine.id + '|' + (inc.site || ''), at = +new Date(inc.state.opened_at);
    const seen = inc.state.resolved_at ? past : open;
    let e = seen.get(key);
    // What is open on a machine is one matter however it began.
    if (!e || e.names.has(inc.monitor) || seen === past && Math.abs(at - e.at) > TOGETHER) {
      e = { machine, items: [], names: new Set() };
      seen.set(key, e);
      out.push(e);
    }
    e.items.push(inc);
    e.names.add(inc.monitor);
    e.at = at;
  }
  const name = new Intl.Collator(undefined, { numeric: true }); // "web 2" before "web 10"
  return out.map((e) => {
    if (!e.items) return e;
    return e.items.length === 1 ? { inc: e.items[0] } : { machine: e.machine, items: e.items.sort((a, b) => name.compare(a.title, b.title)) };
  });
}

// machineReasons counts why the services of an entry fail, most frequent
// first; label names the reason of one.
export function machineReasons(items, label) {
  const n = new Map();
  for (const inc of items) n.set(label(inc), (n.get(label(inc)) || 0) + 1);
  return [...n].sort((a, b) => b[1] - a[1]).map(([what, k]) => (n.size > 1 ? `${what} (${k})` : what)).join(' · ');
}

// machineNames turns failing monitors into what a sentence names: a
// machine once for two or more of its services, every other one by itself.
export function machineNames(rows, machines) {
  const items = rows.map((r) => ({ monitor: r.name, title: r.title, state: { opened_at: 0 }, row: r }));
  return byMachine(items, machines).map((e) => (e.items ? { machine: e.machine, n: e.items.length } : { row: e.inc.row, n: 1 }));
}
