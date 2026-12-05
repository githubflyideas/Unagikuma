# Working on Unagikuma

## Eval-driven changes

Every change to what Unagikuma checks or sends follows these steps, in order:

1. Write or extend the eval first (`eval/`), from the service's or protocol's public behaviour, never from either product's code.
2. Calibrate it on Uptime Kuma 2.5.13 (`eval/<name>/eval.sh uptime-kuma <dir>`): it must get its expected results. A check it cannot pass with its real inputs is left out or listed as a known failure with the evidence; inputs are never faked to make it pass.
3. Freeze it: update `FROZEN.sha256` and `expected-uptime-kuma.txt`. From here the checks are not edited to suit Unagikuma.
4. Change the code until the eval passes, then record `expected-unagikuma.txt`.
5. CI (`ci.yml`, job `eval`) fails when a check that passed before stops passing. Scores are in the run summary.
6. A later change to a frozen check is a new calibration: `eval-calibrate.yml` must be green on Uptime Kuma before it is merged.

No Uptime Kuma code is copied into this repository; it is fetched only to calibrate.
