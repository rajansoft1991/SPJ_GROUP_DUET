# Dashboard menus and plug-in registry

| Field | Entry |
|---|---|
| Assignment | Local Common UI from 28 December 2026 and the plug-in registry of 29 December 2026, in one pull request to `main`. |
| Branch | `cursor/dashboard-menu-9bfb` from main `f4e5357621f3522267a09618a1788b54a2f0d659` |
| Current developer | Cursor, 29 December 2026. Rajan asked to push this local work. |
| Previous pushed SHA | none |
| What changed | Dashboard is a menu. Company and financial year stay off Admin and Master Dashboard. Inventory masters sit under Inventory. Group ledgers sit under Party Masters. Each menu row is shown once, with a plus for a new entry. Business Operations is grouped by sales, purchase, stock and finance. Police stations title no longer includes the Hindi word. A later business module can be installed, switched on or off per company, and removed. Common modules stay installed. A module switch grants no right. |
| Not included | No specific business module. No branch-wise module switch. No change to the six organisation levels, posting rules or rights. |
| Checks | Plugin install, switch and remove test. Archcheck, route inventory, readiness upgrade. Frontend typecheck and navigation tests. Isolated preview schema 112. |
| Petroleum | Not included. |
