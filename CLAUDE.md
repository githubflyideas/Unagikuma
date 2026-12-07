# Working on Unagikuma

## Eval-driven changes

Every change to what Unagikuma checks or sends follows these steps, in order:

1. Write or extend the eval first (`eval/`), from the service's or protocol's public behaviour.
2. Make sure the eval itself is right before relying on it, then freeze it (`FROZEN.sha256`). From here the checks are not edited to suit the code.
3. Change the code until the eval passes, then record `expected-unagikuma.txt`.
4. CI (`ci.yml`, job `eval`) fails when a check that passed before stops passing. Scores are in the run summary.
5. A change to a frozen check is reviewed on its own, as a change to the eval, not together with the code it would let pass.

## Design aim: safe against bad settings, never an attack source

Unagikuma connects to whatever it is told to, with the credentials it is given. Two things follow, and every new check, option and notification is built to them:

1. **A wrong setting must not hurt.** Every number a user can set has a lower and an upper bound; a value outside it, or an option the check does not take, is refused when the file is loaded, naming the line, and is never guessed at or silently clamped. A setting that is allowed but costly (a short interval, many attempts, many members) still cannot starve the other monitors.
2. **Unagikuma must not become the attacker.** Nothing a peer sends is trusted: every read has a size cap and a deadline (bytes, lines, headers, redirects, nesting, counts), so a silent, slow, endless or lying service ends the check as "down" in its own timeout and a bounded amount of memory. One check sends a bounded number of packets or requests, with no retry storm and no amplification (a small UDP probe never asks for a large answer), and a non-administrator cannot aim a check, a redirect or a test run at this machine itself or its network. Secrets go only to the host they were set for, and never into a log, an error or a result.

Both are scored, not promised: a new check comes with a scenario against a misbehaving peer (`eval/hostile`) or a bad setting, written first and frozen like any other.
