# F25: sign-in and recovery (B05)

Owner decisions: B05 decision 2 (2026-12-17 19:45Z) and the F25 answer (2026-12-17 20:14Z), both
verbatim in `docs/B05_OWNER_DECISIONS.md`.

## What the code does now

| Rule | Where | Setting (default) |
|---|---|---|
| Two-step sign-in compulsory for privileged users; optional for everyone else | `internal/auth/mfa.go` `adminSQL`, `Authenticate`, `RequireMFAReady` | `MFA_FOR_ADMINS` (on; `false` turns it off) |
| Privileged = super admin; Group Admin or Company Admin role; any role valid today that can create, edit, delete, approve or import users or roles; approve payments, journals, bank or period entries; create, edit, delete, approve or import payroll runs or payslips; edit, delete, approve or import employee records | `adminSQL` | |
| A privileged user cannot turn it off | `DisableMFA` (409 `mfa_required`) | |
| Until set up, a privileged user can only set it up (every other route answers 403 `mfa_setup_required`) | `RequireMFAReady` | |
| Setup signs out other devices; recovery codes shown once, each works once, use is audited and mailed | existing #14 code | |
| Controlled emergency recovery (lost phone and lost codes): server console only, needs operator name and reason, signs out everywhere, audited `auth.mfa_emergency_reset`, user mailed; the requirement stays, so the user sets it up again | `api -mfa-reset <email> -operator <name> -reason <why>` | |
| Sign-out after 15 minutes without activity, on any request and on renewal; audited `auth.session_idle_timeout` | `Authenticate`, `Refresh` | `SESSION_IDLE_TIMEOUT` (15m) |
| No session longer than 8 hours from sign-in; renewal never extends it | `createSession`, `Refresh` | `REFRESH_TOKEN_TTL` (8h) |

Ordinary activity touches last_used_at at one-second granularity. Only renewal updates rotated_at, so ordinary activity cannot reopen the parallel-tab grace window. The frontend needs no change: a refused request sends the user to the
sign-in page, and `mfaSetupRequired` already opens the setup page.

## Evidence

`TestF25SignInAndRecovery` (`backend/cmd/api/f25_signin_db_test.go`), on a disposable database
with synthetic users and a local mail sink (no real mail); in the CI step "B05 evidence".

| # | Check | Result |
|---|---|---|
| 0 | Shipped defaults: MFA for privileged on, idle 15m, longest session 8h | pass |
| 1 | Super admin, user admin, payment approver, payroll admin, HR admin must set up (403 on business routes); clerk with view rights and a user admin whose role ended yesterday need not | pass |
| 2 | Setup signs other devices out; password alone then gives only a step; privileged cannot turn it off; recovery code signs in once, is audited and mailed | pass |
| 3 | Emergency reset: short reason and unknown email refused; live session ended; audited with operator; mailed; setup required again; old recovery codes dead | pass |
| 4 | 14 minutes idle works and counts as activity; 16 minutes idle ends the session on a request and on renewal; audited once each | pass |
| 5 | Session ends 8 hours after sign-in; renewal does not move the end; past it, requests and renewal refused | pass |
| 6 | Forgotten password: same answer for unknown email and no mail to it; two links, the newer used, both dead afterwards; sessions from before ended; old password refused; change mailed | pass |
| 7 | Password change keeps this device, ends the others | pass |
| 8 | Two tabs renewing with the same token at once both work; the old token used two minutes later ends the session, audited | pass |
| 9 | Shared device: after sign-out the saved access and renewal tokens are refused; a second user sees only their own account | pass |
| 10 | The audit log holds none of the passwords, authenticator secret, recovery codes or link tokens used; every sign-in event kind is present | pass |

Older test suites that sign in as demo or synthetic admins without an authenticator app now set
`MFA_FOR_ADMINS=false` explicitly, with a comment pointing here; the default itself is checked
by this test and by `internal/config` `TestMFAForAdminsOnByDefault`.

## Limits and open points

- CR1 caps even older configured lifetimes at 8 hours absolute and 15 minutes idle. Pre-existing sessions also expire at created_at plus 8 hours at the latest. Explicit MFA_FOR_ADMINS=false remains a deployment override. Check this before rollout. An active direct privilege exception also requires MFA, conservatively including dormant broad exceptions pending review. No deployment settings changed.
- A dedicated rotation timestamp (00050) protects the parallel-tab grace interval. Expired and removed exceptions stop requiring MFA unless another policy requires it.
- Lockout after five wrong passwords or codes stays temporary (15 minutes), as the owner asked:
  no permanent automatic lock.
