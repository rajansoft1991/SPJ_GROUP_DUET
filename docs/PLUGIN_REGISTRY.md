# Plug-in registry

Common modules (Sales, Purchase, Inventory and the rest) stay installed. A specific business is added later as its own module.

1. The build registers the business module (`plugin.Register`) and its pages in `DESTINATIONS`, each with that module code and the dashboard area it belongs to.
2. A group administrator installs it on Admin Dashboard → Business Modules. Install does not switch it on and grants no right.
3. The company switch turns it on or off. On, its pages appear on Master Dashboard, Business Dashboard and Admin Dashboard for users who already have the right. Off, those pages leave the menus and the server refuses its calls.
4. Remove is allowed only when every company has it off. The module leaves the project. Its records stay, and a later install shows them again.

Administration cannot be switched off. A common module cannot be removed; switch it off for the company instead.
