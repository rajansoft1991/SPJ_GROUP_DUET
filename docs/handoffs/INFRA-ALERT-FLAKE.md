# Scheduled backup alert test

| Field | Entry |
|---|---|
| Assignment | Post-merge main `6554f5a` failed Infrastructure. B07 waits until main is green. |
| Current developer | CURSOR-INFRA-FLAKE since 2026-12-24T07:27:26Z |
| Branch | `cursor-infra-alert-flake-9bfb` → `main` |
| Started from main | `6554f5a11bd6c55b58fbc5c8238b7c1281670d81` |
| Failure | Infrastructure [51534676135](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/51534676135): `scheduled dump failure emits one scheduled dump marker`. Main CI [51534676047](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/51534676047) passed. |
| Cause | The test set `BACKUP_TIME` to the current minute, then started the container. `backup.sh` checks the minute once and otherwise sleeps 20 seconds. A minute change before that check made the test wait past its 40 second poll. The same test passed on `8ebc504`. |
| Fix | Sample `BACKUP_TIME` only when the clock second is 25 or earlier. Production `backup.sh` is unchanged. |
| Data effects | None. |
