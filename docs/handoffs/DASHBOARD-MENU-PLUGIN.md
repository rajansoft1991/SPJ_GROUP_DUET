# Dashboard menus and plug-in registry

| Field | Entry |
|---|---|
| Assignment | Local Common UI from 28 December 2026 and the plug-in registry of 29 December 2026, in one pull request to `main`. |
| Branch | `cursor/dashboard-menu-9bfb` from main `f4e5357621f3522267a09618a1788b54a2f0d659` |
| Current developer | Cursor, 29 December 2026. Rajan asked to push this local work. |
| Previous pushed SHA | `352bfd4297d1b25a8d9e3d5252040d9646874347` |
| What changed | Dashboard is a menu. Company and financial year stay off Admin and Master Dashboard. Inventory masters sit under Inventory. Group ledgers sit under Party Masters. Each menu row is shown once, with a plus for a new entry. Business Operations is grouped by sales, purchase, stock and finance. Police stations title no longer includes the Hindi word. A later business module can be installed, switched on or off per company, and removed. Common modules stay installed. A module switch grants no right. Install, remove and company or type switches share one module lock. A repeated Install keeps every company switch. Reinstall after Remove leaves every company off. A new company keeps installed business modules off and keeps Common module behaviour and the saved type lists. Only a project-wide administrator installs or removes. A group administrator switches modules for that group's companies. Geography and Reference VIEW open Master Dashboard, the sidebar and search. Day Book, TDS, Godown stock and Stock ledger sit once under Reports in both menu styles. |
| Not included | No specific business module. No branch-wise module switch. No change to the six organisation levels, posting rules or rights. |
| Checks | Plugin lock, repeated install, reinstall off, new-company off, and two-group install scope tests. Frontend navigation tests for Reports and Geography or Reference VIEW. |
| Petroleum | Not included. |
