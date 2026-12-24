# Working on Unagikuma

## Evals and test harnesses stay out of the repository

The frozen evals, their stand-in servers and any scripts that compare Unagikuma with other tools are kept outside this repository, not in `eval/` and not run by CI. Do not add them here. The unit tests (`*_test.go`) and the browser tests in `e2e/` stay.

A change to what Unagikuma checks or sends is still written against the service's or protocol's public behaviour first, with the check written down and fixed before the code is changed to meet it, and a change to a fixed check is reviewed on its own.

## Design aim: safe against bad settings, never an attack source

Unagikuma connects to whatever it is told to, with the credentials it is given. Two things follow, and every new check, option and notification is built to them:

1. **A wrong setting must not hurt.** Every number a user can set has a lower and an upper bound; a value outside it, or an option the check does not take, is refused when the file is loaded, naming the line, and is never guessed at or silently clamped. A setting that is allowed but costly (a short interval, many attempts, many members) still cannot starve the other monitors.
2. **Unagikuma must not become the attacker.** Nothing a peer sends is trusted: every read has a size cap and a deadline (bytes, lines, headers, redirects, nesting, counts), so a silent, slow, endless or lying service ends the check as "down" in its own timeout and a bounded amount of memory. One check sends a bounded number of packets or requests, with no retry storm and no amplification (a small UDP probe never asks for a large answer), and a non-administrator cannot aim a check, a redirect or a test run at this machine itself or a cloud metadata address, nor lift the metadata guard; the local network stays theirs to check. Secrets go only to the host they were set for, and never into a log, an error or a result.

Both are tested, not promised: a new check comes with a test against a misbehaving peer or a bad setting, written first.

## Before a review or a push: the checklist

An outside reviewer found what our own tests missed. Do what they did:

1. For every input a stranger controls (a body, a header, a stream, a file, a result from a monitored service), ask what bounds it: bytes, time, rate, count. If nothing does, that is the bug.
2. Test the attacker's real move with measured numbers, not only the obvious one. A client that stalls is cut off; a client that sends one byte every few seconds is a different test.
3. When one case is fixed, look for its siblings (other channels, other routes, other writers) and fix or list them in the same change.
4. Anything that writes to the database from the monitoring loop must give up in about a second and keep the data, never wait on another process.
5. Text that is published (CHANGELOG, docs, release notes) writes `@names` in code; a test checks it.
6. Run the frozen evals before pushing; a drop in any of them is a regression until shown otherwise.
