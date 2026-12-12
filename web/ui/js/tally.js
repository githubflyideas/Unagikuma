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
  let problems = crit + deg, confirming = 0, handled = 0;
  if (own) {
    problems = own.unhandled || 0;
    confirming = own.confirming || 0;
    // Failing, but every incident is acknowledged or silenced.
    if (problems === 0 && confirming === 0) handled = crit + deg;
  }
  const attention = crit + deg + unknown;
  const total = c.total != null ? c.total : ok + attention + paused + (c.pending || 0);
  return { ok, problems, confirming, handled, unknown, paused, total, critical: crit, attention,
    pending: Math.max(0, total - ok - attention - paused) };
}
