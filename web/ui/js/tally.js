// How many monitors there are of each kind, counted once and in one place
// for the headline of the Overview and of the public status page.
//
// "Problems" is exactly the number the sidebar badge and the Needs
// attention list show (the installation's unhandled incidents), so the
// three can never differ. Everything else that is not OK is named apart,
// never folded into that number: a failing monitor that is still being
// confirmed, one that is failing but already taken on, and one that
// cannot be judged (UNKNOWN: its network is down, or a secret is
// missing; it has no incident, so it is not a problem to handle).
// This file has no imports so that a test can run it on its own.

// tallyOf reduces the status counts to the numbers the sentence needs.
// own, when given, is what the installation itself reports (the
// overview's unhandled and confirming); without it (the public status
// page, which has no incidents) a problem is a monitor that is critical
// or degraded.
export function tallyOf(counts, own) {
  const c = counts || {};
  const ok = c.ok || 0;
  const crit = c.critical || 0, deg = c.degraded || 0;
  const unknown = c.unknown || 0;
  const paused = (c.paused || 0) + (c.maintenance || 0);
  let problems = crit + deg, confirming = 0, handled = 0, degraded = 0;
  if (own) {
    problems = own.unhandled || 0;
    confirming = own.confirming || 0;
    // Only a confirmed critical opens an incident, so only critical can be
    // taken on: failing, but every incident acknowledged or silenced.
    if (problems === 0 && confirming === 0) handled = crit;
    // Degraded (partial or slow) opens none: it is named apart.
    degraded = deg;
  }
  const attention = crit + deg + unknown;
  const total = c.total != null ? c.total : ok + attention + paused + (c.pending || 0);
  return { ok, problems, confirming, handled, degraded, unknown, paused, total, critical: crit, attention,
    pending: Math.max(0, total - ok - attention - paused) };
}

// statusOf is the state the headline's mark shows: the worst thing that is
// going on. A problem with no failing monitor (a system incident, such as
// a channel that fails) still is one: the mark is never the OK tick while
// the sentence counts a problem.
export function statusOf(tl) {
  if (tl.total === 0 || (tl.ok === 0 && tl.attention === 0 && tl.problems === 0 && tl.pending === 0)) return 'paused';
  if (tl.critical) return 'critical';
  if (tl.attention > 0 || tl.problems > 0) return 'degraded';
  return tl.pending > 0 ? 'pending' : 'ok';
}
