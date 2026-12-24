# F52 · G6 module configuration and both menus

Modules menu, Business menu, dashboard and search come from `frontend/src/lib/menu.ts`. A module switch grants nothing.

## Proof

`TestF52ModuleMenus` runs `TestF21ModuleDecisionPath`. Frontend `navigation.test.ts` keeps both menus on the same pages.
