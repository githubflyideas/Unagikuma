# Working on Unagikuma

## Eval-driven changes

Every change to what Unagikuma checks or sends follows these steps, in order:

1. Write or extend the eval first (`eval/`), from the service's or protocol's public behaviour.
2. Make sure the eval itself is right before relying on it, then freeze it (`FROZEN.sha256`). From here the checks are not edited to suit the code.
3. Change the code until the eval passes, then record `expected-unagikuma.txt`.
4. CI (`ci.yml`, job `eval`) fails when a check that passed before stops passing. Scores are in the run summary.
5. A change to a frozen check is reviewed on its own, as a change to the eval, not together with the code it would let pass.
