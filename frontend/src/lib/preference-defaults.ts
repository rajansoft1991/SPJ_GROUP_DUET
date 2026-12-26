// Shared by the server (theme script in <head>) and the client. Keep free of "use client".

export type ThemeMode = "light" | "dark" | "system";
export type Accent =
  | "blue"
  | "indigo"
  | "violet"
  | "emerald"
  | "teal"
  | "rose"
  | "orange"
  | "slate";
export type MenuLayout = "vertical" | "horizontal";
export type Density = "comfortable" | "compact";
export type Radius = "none" | "small" | "medium" | "large";

export type Preferences = {
  theme: ThemeMode;
  accent: Accent;
  layout: MenuLayout;
  sidebarCollapsed: boolean;
  density: Density;
  radius: Radius;
};

export const DEFAULT_PREFERENCES: Preferences = {
  theme: "system",
  accent: "blue",
  layout: "vertical",
  sidebarCollapsed: false,
  density: "comfortable",
  radius: "medium",
};

export const ACCENTS: { value: Accent; label: string; swatch: string }[] = [
  { value: "blue", label: "Blue", swatch: "oklch(0.546 0.245 262.9)" },
  { value: "indigo", label: "Indigo", swatch: "oklch(0.511 0.262 277)" },
  { value: "violet", label: "Violet", swatch: "oklch(0.541 0.281 293)" },
  { value: "emerald", label: "Emerald", swatch: "oklch(0.596 0.145 163.2)" },
  { value: "teal", label: "Teal", swatch: "oklch(0.6 0.118 184.7)" },
  { value: "rose", label: "Rose", swatch: "oklch(0.586 0.253 17.6)" },
  { value: "orange", label: "Orange", swatch: "oklch(0.646 0.222 41.1)" },
  { value: "slate", label: "Slate", swatch: "oklch(0.372 0.044 257.3)" },
];

export const STORAGE_KEY = "spj-ui-preferences";

/** Runs in <head> before the first paint so the page never flashes the wrong theme. */
export const themeInitScript = `(function(){try{var d=${JSON.stringify(
  DEFAULT_PREFERENCES,
)};var s=JSON.parse(localStorage.getItem("${STORAGE_KEY}")||"{}");var p=Object.assign({},d,s);var r=document.documentElement;var dark=p.theme==="dark"||(p.theme==="system"&&matchMedia("(prefers-color-scheme: dark)").matches);r.classList.toggle("dark",dark);r.dataset.accent=p.accent;r.dataset.density=p.density;r.dataset.radius=p.radius;r.dataset.layout=p.layout;r.dataset.sidebar=p.sidebarCollapsed?"collapsed":"expanded";}catch(e){}})();`;
