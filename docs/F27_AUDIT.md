# F27: audit trail and security incidents (B05)

Owner decisions: B05 decisions 3, 4 and 6 (2026-12-17 19:45Z), verbatim in
`docs/B05_OWNER_DECISIONS.md`: audit kept at least 8 years (or longer by law), tamper-protected,
shown in Indian time, no secrets; incidents detected, notified and temporarily restricted, never a
permanent automatic lock; when the audit trail cannot be written, sensitive operations stop with no
partial transaction, non-sensitive reads go on, an alert goes out and the missed entries are
reconciled; existing audit records are not deleted.

## What the code does now

| Rule | Where |
|---|---|
| Every entry has actor (`user_id`), time (`at`, stored in UTC), action, entity, scope (`company_id`), result (`success`, `failed`, `refused`) and the request it came from (`request_id`, the same id as the server's request log line) | migration 00048, `internal/audit` `Record` |
| Creator and editor are separate entries with their own actor (for example `role.created` by one admin, `role.updated` by another) | existing entries, checked by the test |
| The trail cannot be updated, deleted or truncated by anyone, the database owner included (trigger), on top of the serving role having no such right (F10); existing entries are kept as they are | migration 00048 |
| Retention: nothing deletes entries, so they are kept for as long as the database and its backups are (at least the 8 years decided). Any future clean-up must keep at least 8 years and needs an owner decision | |
| Secrets never stored: detail keys that name a password, secret, token, one-time code or recovery code are saved as `[redacted]` | `audit` `redact` |
| Indian time: the audit screen shows times in IST whatever the browser's zone | `frontend/src/lib/utils.ts` `formatIST` |
| Audit store failure: an entry written inside a transaction that fails aborts that transaction, so the change is not saved (all business, admin, permission, approval, payroll, MFA and password changes); exports buffer the file and audit in the same transaction, so nothing is sent; a backup download or delete records first and is refused (503 `audit_unavailable`) when it cannot. Reads write no entries and go on | `audit` `Record`, `internal/backup` |
| Missed entry: logged as `SECURITY ALERT`, counted, written to the spool file (`BACKUP_DIR/audit-spool/audit-spool.jsonl`, marked whether its change was rolled back) and mailed to the active super admins within a minute | `audit` `spool`, `Notifier` |
| Reconciliation: `api -audit-reconcile` writes the spooled entries into the trail, each marked reconciled (rolled-back ones as `failed`), and keeps the spool as a dated `.done` file | `cmd/api` |
| Incidents (table `security_incidents`, opened by a trigger on new entries): account locked after five wrong passwords (the existing 15-minute lock); a sign-in token used twice (session already ended); console MFA reset; access rights changed; 20 exports or backup downloads by one user in 10 minutes, which pauses that user's exports and downloads for 15 minutes (429 `exports_paused`, message in IST) | migration 00048, `audit` `ExportsPausedUntil` |
| Notification: every server checks each minute and mails new incidents to the active super admins, each incident once | `audit` `Notifier`, started in `cmd/api/main.go` |

## Evidence

`TestF27AuditAndIncidents` (`backend/cmd/api/f27_audit_db_test.go`), disposable database, synthetic
users, local mail sink; in the CI step "B05 evidence". The IST display is checked by
`frontend/src/lib/f27-audit-time.test.ts`.

| # | Check | Result |
|---|---|---|
| 1 | Role created by one admin and edited by another: two entries with their own actor, company, `success`, the request id sent with each request and the time; a wrong password is recorded as `failed` with its request id | pass |
| 2 | Password, token, one-time code and a nested secret given as details are stored as `[redacted]`; other details kept | pass |
| 3 | `UPDATE`, `DELETE` and `TRUNCATE` on the trail as the database owner are refused; the count is unchanged | pass |
| 4 | With the audit store failing: a role change fails and no role is saved; an export is refused; reading roles works; sign-in goes on; failures counted; alert mail reaches the super admin; the spool holds the entries; after the store recovers, reconcile writes them (the role entry as `failed`, the sign-in as it happened) and closes the spool | pass |
| 5 | Five wrong passwords: one `account_locked` incident, the account stays active with a lock of 15 minutes; a permission change opens `privilege_change`; the 21st export in 10 minutes is refused with an IST time while another user can export; one mail lists the incidents with IST times and all are marked sent; once the pause ends, exports work again | pass |

## Limits and open points

- A database superuser can still switch triggers off; the off-server backups (F08) keep earlier
  copies of the trail. Cryptographic sealing of entries was not built (owner: simple build).
- Ordinary business writes also stop when the trail cannot be written (their entry is in the same
  transaction). This is stricter than the decision, which only requires sensitive work to stop.
- Sign-in, sign-out and session events are recorded best effort (the action has happened); a
  failure is alerted and spooled, not lost.
- Incidents have no screen yet: they are mailed and visible in the audit log entries that opened
  them. The mail needs SMTP set up (`SMTP_HOST`); without it the mail text is only logged.
