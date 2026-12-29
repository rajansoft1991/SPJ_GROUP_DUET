# Channel setup handoff

| Field | Entry |
|---|---|
| Assignment | Email setup, SMS setup and WhatsApp integration screens. Local only; no push and no PR. |
| Branch | `cursor/channel-setup-9bfb` from main `5fe469e6415738bf91749c5a257a8b93fb1915ee`. |
| Schema | Migration `00113_channel_settings.sql` adds `company_channel_settings`. |
| Rights | `admin.company` VIEW to open, EDIT to save. Company-wide only. |
| Secrets | Sealed with the MFA key and AAD `spj-channel-v1`. GET returns set flags only. A blank secret keeps the saved one. |
| Email | Invoice email uses the company SMTP account when Email setup is on; otherwise the server SMTP account. |
| SMS and WhatsApp | Setup only. No customer message is sent in this batch. SMS is stored for later billing and payment notices. |
| Checks | `go test` admin, auth, mail, sales, archcheck, route inventory, F37 migration guard. Frontend navigation tests and typecheck. Local preview: save and reload the three screens; secrets stayed hidden. |
| Not done | No live SMS or WhatsApp send. No production deploy. |
