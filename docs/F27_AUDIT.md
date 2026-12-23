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
| New application events record available actor (`user_id`), time (`at`, stored in UTC), action, entity, scope (`company_id`), result (`success`, `failed`, `refused`) and the request it came from (`request_id`, the same id as the server's request log line) | migration 00048, `internal/audit` `Record` |
| Creator and editor are separate entries with their own actor (for example `role.created` by one admin, `role.updated` by another) | existing entries, checked by the test |
| The trail cannot be updated, deleted or truncated by anyone, the database owner included (trigger), on top of the serving role having no such right (F10); existing entries are kept as they are | migration 00048 |
| Retention policy is at least eight years, longer for legal holds. The application has no purge. Off-site archive, access control, restore exercises, storage capacity and retention verification remain operator responsibilities. No eight-year archive has been demonstrated. | |
| Secrets never stored: detail keys that name a password, secret, token, one-time code or recovery code are saved as `[redacted]` | `audit` `redact` |
| Indian time: the audit screen shows times in IST whatever the browser's zone | `frontend/src/lib/utils.ts` `formatIST` |
| Audit store failure: an entry written inside a transaction that fails aborts that transaction, so the change is not saved (all business, admin, permission, approval, payroll, MFA and password changes); exports buffer the file and audit in the same transaction, so nothing is sent; a backup download or delete records first and is refused (503 `audit_unavailable`) when it cannot. Sensitive reads and refused access record route templates and status without bodies or query strings. Ordinary reads remain available | `audit` `Record`, `internal/backup` |
| Missed entry: logged as `SECURITY ALERT`, counted, written to the spool file (`BACKUP_DIR/audit-spool/audit-spool-<eventId>.pending.jsonl`, marked whether its change was rolled back) and mailed to the active super admins within a minute | `audit` `spool`, `Notifier` |
| Reconciliation: `api -audit-reconcile` writes the spooled entries into the trail, each marked reconciled (rolled-back ones as `failed`), and keeps the spool as a unique `.done.jsonl` file | `cmd/api` |
| Incidents (table `security_incidents`, opened by a trigger on new entries): account locked after five wrong passwords (the existing 15-minute lock); a sign-in token used twice (session already ended); console MFA reset; access rights changed; 20 exports or backup downloads by one user in 10 minutes, which pauses that user's exports and downloads for 15 minutes (429 `exports_paused`, message in IST) | migration 00048, `audit` `ExportsPausedUntil` |
| Notification: every server checks each minute and mails new incidents to the active super admins, marking delivery only after SMTP accepts mail for all active recipients. A failure after partial delivery may cause repeat mail | `audit` `Notifier`, started in `cmd/api/main.go` |

## Evidence

`TestF27AuditAndIncidents` (`backend/cmd/api/f27_audit_db_test.go`), disposable database, synthetic
users, local mail sink; in the CI step "B05 evidence". The IST display is checked by
`frontend/src/lib/f27-audit-time.test.ts`.

| # | Check | Result |
|---|---|---|
| 1 | Role created by one admin and edited by another: two entries with their own actor, company, `success`, the server-issued `X-Request-ID` returned with each response and the time. A wrong password is recorded as `failed` with its own server-issued ID. Client IDs are ignored | pass |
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
  failure is alerted and spooled when storage works. An unavailable disk or a crash before persistence may lose evidence. Inspect server errors and incomplete files.
- Incidents have no screen yet: they are mailed and visible in the audit log entries that opened
  them. The mail needs SMTP set up (`SMTP_HOST`); without it incidents remain unsent. Audit-write failure counters are local to the API process. Check spool and service logs after restarts.

## Correction round 1

- Migration 51 adds a unique replay ID without changing existing rows. Admin audit reads show historic failed sign-ins as failed and ambiguous pre-48 outcomes as unknown. The raw default from 48 alone cannot prove success.
- All Download and Print permissions including PDFs, payroll ECR and ESI, and the separate backup route check the same pause. An export event records authorized preparation. A final session and rights check runs before bytes leave the server. A stream already in progress cannot be recalled. Blank templates contain no business records. Backup deletion and download distinguish the mandatory attempt from the subsequent outcome. Investigate a request with no outcome before retrying.
- For recovery, isolate old writers before processing legacy audit-spool.jsonl. Preserve the entire restricted directory, investigate .tmp files manually, restore the audit store, then run api -audit-reconcile for each spool directory. Repeat until no pending files remain. Match request_id and original timestamps. Replaying a published event or the same unedited legacy file cannot insert a second copy. Keep originals and archives protected. Do not edit lines or reorder old files.
- The additional F27 tests use B04 schema 46 with synthetic session and audit history, mixed exports, an audit outage, interrupted replay with a real child writer, retry, a missing backup during deletion, a revoked pending download and a local mail sink. Missing recipients and log-only delivery retain pending incidents.

### Controlled incident closure

After investigating and confirming delivery, record the decision in the restricted case register. Only an authorized database owner using the maintenance connection should execute this parameterized statement, with the incident ID, approving active super-admin UUID and non-sensitive case reference. Require one inserted row. Zero means stop and check identity, notification or prior closure. Verify the audit entry against the case. Closing neither deletes evidence nor bypasses any restriction.

```sql
-- F27 closure statement
INSERT INTO audit_log(user_id,company_id,action,entity,entity_id,details,result,request_id)
SELECT u.id,s.company_id,'incident.closed','security_incident',s.id::text,
       jsonb_build_object('operator',session_user,'case', $3::text),'success',$3::text
FROM security_incidents s JOIN users u ON u.id=$2
WHERE s.id=$1 AND s.notified_at IS NOT NULL AND u.is_super_admin AND u.status='active'
  AND $3::text ~ '^[A-Za-z0-9_-]{4,60}$'
  AND session_user=(SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname=current_database())
ON CONFLICT DO NOTHING;
```

## Round 2 invoice email and sensitive outbound review

1. The invoice PDF uses the Print permission. A successful, committed `sales.invoice_email_requested` record reserves one attempt per company, user, invoice and dispatch ID. The dialog keeps its ID across retries. Clients without an ID use a digest of the resolved payload and invoice version. Replaying the same attempt returns 409 without sending again. Preserve these audit records when planning retention.
2. A second transaction rechecks current rights, export pause and posted invoice version within the permitted branch and type. It stages the history and mandatory `sales.invoice_emailed` record, then checks the access deadline before calling SMTP. A failed check or audit write prevents dispatch. The locks cover the bounded SMTP call (up to 40 seconds). Empty CC is an empty list.
3. SMTP acceptance commits the history. Inbox delivery cannot be guaranteed. A broken QUIT after acceptance is harmless. Explicit refusal rolls back history and records failure. A lost DATA response marks acceptance unconfirmed. Accepted mail with a failed history commit is flagged separately. Successful email exports join the other exports in the 20-in-10-minutes rule. The recovery path also counts possible exposure after a lost reply or failed history commit without creating false sent history.
4. For a missing outcome, `sales.invoice_email_unconfirmed` or `sales.invoice_email_history_failed`, correlate the dispatch key, request ID, invoice, time, audit spool and SMTP logs before considering a new attempt. Opening a new dialog creates a fresh ID on supported browsers. Never resend automatically. SMTP and PostgreSQL cannot commit atomically. A process crash or second outage can leave only the reservation and require manual reconciliation of history and burst counts.
5. The reset and invitation routes now commit the token and mandatory audit entry together before queuing mail. The public response stays generic during an audit outage. Password and MFA change notifications follow protected state changes. Incident and outage alerts retain their own retry path so a failing audit store cannot silence them. The existing PDF, HR and backup release checks remain in place.

Regression evidence uses synthetic addresses and local SMTP only. See `TestF24CR1Types` for the dispatch matrix and `TestF27AuditAndIncidents` for the link outage and export controls.

## Migration 00048 rollback boundary

The Down step always raises an error before any schema or data change. This protects incident history, request IDs, audit results and append-only triggers even when a database contains no incidents. Use a forward repair. Preserve later events and spool evidence and rehearse any recovery on a separate database. The refusal protects this migration only. A multi-step downgrade can already have applied later migrations before reaching 48. Do not run a blanket downgrade or use an older migration bundle.

TestF27AuditAndIncidents exercises a real Goose rollback at version 48 on a disposable database. It verifies that the version, incident link, request ID, failed outcome and update protection survive. The separate CODE-LOCK-01 test exercises only migration 45.
