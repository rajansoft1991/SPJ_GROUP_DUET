/**
 * Duet D3 (demo): the plug-in business modules this frontend build carries. A build sets
 * SPJ_MODULES (next.config.ts), for example "pump" or "" for Common only; next.config passes it here
 * as NEXT_PUBLIC_SPJ_MODULES. A module not built has no pages (its page files use the
 * page.mod-<code>.tsx name, which only its build reads), no menu entries and no code in the bundle.
 * Common modules are always built.
 */
export const PLUGIN_MODULES = ["pump", "yard", "handling"] as const;

export function builtModules(raw = process.env.NEXT_PUBLIC_SPJ_MODULES): string[] {
  return (raw ?? "pump,handling").split(",").map((s) => s.trim()).filter(Boolean);
}

/** Whether a menu module is in this build: every Common module is; a plug-in only when built. */
export function moduleBuilt(module: string, built = builtModules()): boolean {
  return !(PLUGIN_MODULES as readonly string[]).includes(module) || built.includes(module);
}
