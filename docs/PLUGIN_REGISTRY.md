# Plug-in registry

Common modules (Sales, Purchase, Inventory and the rest) stay installed. A specific business is added later as its own module.

1. The build registers the business module (`plugin.Register`) and its pages in `DESTINATIONS`, each with that module code and the dashboard area it belongs to.
2. A project-wide administrator installs it on Admin Dashboard → Business Modules. Install does not switch it on and grants no right. A repeated Install while it is already installed leaves every company’s ON/OFF setting as it is. A group administrator cannot install or remove it.
3. A group administrator switches it on or off for companies of that group, and sets the category, sub-category and type lists of that group. A newly created company keeps every installed business module off until an authorised administrator turns it on. Common modules still follow the saved type lists. On, its pages appear on Master Dashboard, Business Dashboard and Admin Dashboard for users who already have the right. Off, those pages leave the menus and the server refuses its calls.
4. Remove is allowed only when every company has it off. Install, remove and those switches take one module lock and commit together. The module leaves the project. Its records and saved configuration stay. A later install after Remove leaves every company off until an authorised administrator turns it on again.

Administration cannot be switched off. A common module cannot be removed; switch it off for the company instead.
