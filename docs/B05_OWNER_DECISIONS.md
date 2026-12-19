# B05 owner decisions

Rajan Jaiswal approved the six B05 security policies in the project thread on 2026-12-17 at 19:45:31 UTC (2026-12-18 01:15 IST). His message, word for word:

```
SPJ_GROUP_DUET — B05 | F24–F29
OWNER APPROVAL — ALL SIX SECURITY POLICY DECISIONS

Rajan approves the following six policies for implementation
and verification within B05.

1. ACCESS CONTROL POLICY — APPROVED

- Follow least privilege and deny-by-default principles.
- Access must respect authorised Group, Company, Branch,
  Business Type, Department, Role and Action permissions.
- Business mapping must never automatically grant access.
- View, Add, Edit, Delete, Approve, Print, Export and
  administrative permissions must be independently controlled.
- Universal Master definitions must remain available across
  authorised Group businesses and financial years.
- Universal availability must not expose private company,
  branch, financial or employee information.
- Enforce permissions consistently in frontend, backend,
  database queries, reports, exports and background jobs.
- Preserve all previously approved architecture decisions.

2. MFA POLICY — APPROVED

Mandatory MFA for:
- Super Admin and Group Admin
- Security and User Administrators
- Financial and Payment Approvers
- Payroll and sensitive HR administrators
- Backup, recovery and other privileged administrators

Optional MFA for ordinary users.

Provide secure MFA enrolment, recovery codes, audited
recovery and session invalidation after sensitive changes.

Prevent administrator lockout through a documented,
controlled emergency recovery process.

3. AUDIT RETENTION POLICY — APPROVED

- Minimum retention of mandatory audit history: 8 years.
- Follow longer applicable statutory retention requirements.
- Maintain searchable recent records and protected archives.
- Audit records must be protected against unauthorised
  modification and deletion.
- Record actual actor, original creator, editor, timestamp,
  action, applicable scope, result and correlation ID.
- Store timestamps consistently and display in Indian time.
- Never record passwords, OTPs, tokens, secrets or unnecessary
  sensitive personal information.
- Support future configurable retention and legal holds.
- Do not delete existing audit records in this batch.

4. SECURITY INCIDENT POLICY — APPROVED

- Detect and record suspicious authentication activity,
  repeated failures, unauthorised access attempts, abnormal
  sensitive exports and privilege changes.
- Notify authorised administrators immediately when a
  serious incident is detected.
- Temporarily restrict affected accounts or sessions for
  confirmed high-risk incidents.
- Avoid unnecessary disruption to unaffected businesses.
- Preserve investigation evidence.
- Provide controlled recovery, administrator unlock and
  incident closure records.
- Avoid permanent automatic account locking.

5. PERMISSION REVOCATION POLICY — APPROVED

- Apply permission removal, account disabling, role changes
  and delegation expiry on the next protected request.
- Maximum permitted propagation time across supported
  instances and sessions: 60 seconds.
- Sensitive operations must always revalidate current rights
  before committing the operation.
- Invalidate affected caches, sessions and download rights.
- Verify multiple tabs, shared devices, stale sessions,
  background jobs and server restart behaviour.
- Do not rely exclusively on token expiry.

6. AUDIT FAILURE POLICY — APPROVED

If mandatory audit recording fails, block sensitive
operations safely, including:

- Permission and role changes
- Administrator and security configuration changes
- Financial approvals and sensitive financial changes
- Payroll changes
- Sensitive exports
- Account recovery and MFA changes
- Other operations requiring mandatory audit evidence

Ordinary authorised non-sensitive read-only operations
may continue.

Ensure no partial transactions, unintended financial
postings or duplicate operations occur.

Generate an independent operational alert where possible.
Provide controlled recovery and reconciliation after
audit storage becomes available again.

GENERAL IMPLEMENTATION INSTRUCTIONS

- Record these six owner-approved decisions in the relevant
  documentation, B05 handoff and PR description.
- Preserve the locked six-level organisation architecture.
- Preserve G1–G7, G6a/G6b, F18–F23 and CODE-LOCK-01.
- Preserve optional Head Office and both navigation styles.
- Keep Universal Master architecture independent of
  Financial Year, Company and Branch for shared definitions.
- Prefer simple, maintainable and efficient implementation.
- Avoid unnecessary dependencies and overengineering.
- Use isolated synthetic data for all verification.
- Do not change live data, production permissions,
  credentials, deployment or repository settings.
- Complete positive, negative and regression testing.
- Verify actual enforcement, not documentation alone.
- Clearly report any existing vulnerability, limitation
  or unresolved dependency.
- Continue F24–F29 sequentially under the existing B05 PR.
- These six decisions are approved. Do not request the
  same decisions again.
- If a genuinely new owner decision is required, ask
  separately with your recommendation.
- F28 requires actual approved staging evidence.
- Do not bypass any remaining verification gate.

Complete B05, push all corrections, verify final CI and
prepare the PR for independent Codex review.

Do not merge.
Do not start B06.

Owner approval: Rajan Jaiswal
```

The proposal he answered (19:35 UTC) offered shorter defaults; where his text differs, his text is the decision.

## F25 sign-in decision (2026-12-17T20:14:07Z, Rajan Jaiswal, in the project chat)

Question put to Rajan: (1) idle sign-out after 30 minutes, longest session 7 days; (2) MFA on by default after merge for the approved list (Super/Group Admin, User Admin, payment approver, payroll/HR admin, backup admin), emergency recovery documented.

Rajan's answer, verbatim:

```
15 minute kuch na karne par session khatm, dobara sign-in; koi session 8 ghante se zyada nahi.
Mfa ke liye user ke aage approve
```

Read as: idle sign-out after 15 minutes; no session longer than 8 hours (absolute, from sign-in); MFA proposal (2) approved for the listed users, on by default.
