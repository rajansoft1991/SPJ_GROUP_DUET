"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";

import {
  DEFAULT_PREFERENCES,
  STORAGE_KEY,
  type Preferences,
} from "./preference-defaults";

export * from "./preference-defaults";

function systemDark() {
  return typeof window !== "undefined" && window.matchMedia("(prefers-color-scheme: dark)").matches;
}

function applyToDocument(p: Preferences, animate: boolean) {
  const root = document.documentElement;
  if (animate) {
    root.classList.add("theme-transition");
    window.setTimeout(() => root.classList.remove("theme-transition"), 250);
  }
  root.classList.toggle("dark", p.theme === "dark" || (p.theme === "system" && systemDark()));
  root.dataset.accent = p.accent;
  root.dataset.density = p.density;
  root.dataset.radius = p.radius;
  root.dataset.layout = p.layout;
  root.dataset.sidebar = p.sidebarCollapsed ? "collapsed" : "expanded";
}

function readStored(): Preferences {
  try {
    return { ...DEFAULT_PREFERENCES, ...JSON.parse(localStorage.getItem(STORAGE_KEY) || "{}") };
  } catch {
    return DEFAULT_PREFERENCES;
  }
}

type Ctx = {
  prefs: Preferences;
  ready: boolean;
  resolvedTheme: "light" | "dark";
  update: (patch: Partial<Preferences>) => void;
  reset: () => void;
  /** Adopt preferences saved on the server (called once the user profile loads). */
  hydrateFromServer: (server: Partial<Preferences> | null | undefined) => void;
  /** Called after each change so it can be saved for the signed-in user. */
  setPersist: (fn: ((p: Preferences) => void) | null) => void;
};

const PreferencesContext = createContext<Ctx | null>(null);

export function PreferencesProvider({ children }: { children: React.ReactNode }) {
  const [prefs, setPrefs] = useState<Preferences>(DEFAULT_PREFERENCES);
  const [ready, setReady] = useState(false);
  const [osDark, setOsDark] = useState(false);
  const persistRef = useRef<((p: Preferences) => void) | null>(null);
  const hydratedRef = useRef(false);

  useEffect(() => {
    const stored = readStored();
    // eslint-disable-next-line react-hooks/set-state-in-effect -- localStorage is only readable after mount
    setPrefs(stored);
    setOsDark(systemDark());
    setReady(true);
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const onChange = () => setOsDark(mq.matches);
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, []);

  useEffect(() => {
    if (ready) applyToDocument(prefs, false);
  }, [prefs, osDark, ready]);

  const commit = useCallback((next: Preferences, fromUser: boolean) => {
    setPrefs(next);
    localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
    applyToDocument(next, fromUser);
    if (fromUser) persistRef.current?.(next);
  }, []);

  const update = useCallback(
    (patch: Partial<Preferences>) => commit({ ...readStored(), ...patch }, true),
    [commit],
  );

  const reset = useCallback(() => commit(DEFAULT_PREFERENCES, true), [commit]);

  const hydrateFromServer = useCallback(
    (server: Partial<Preferences> | null | undefined) => {
      if (hydratedRef.current || !server || Object.keys(server).length === 0) return;
      hydratedRef.current = true;
      commit({ ...DEFAULT_PREFERENCES, ...server }, false);
    },
    [commit],
  );

  const setPersist = useCallback((fn: ((p: Preferences) => void) | null) => {
    persistRef.current = fn;
  }, []);

  const resolvedTheme: "light" | "dark" =
    prefs.theme === "system" ? (osDark ? "dark" : "light") : prefs.theme;

  const value = useMemo(
    () => ({ prefs, ready, resolvedTheme, update, reset, hydrateFromServer, setPersist }),
    [prefs, ready, resolvedTheme, update, reset, hydrateFromServer, setPersist],
  );
  return <PreferencesContext.Provider value={value}>{children}</PreferencesContext.Provider>;
}

export function usePreferences() {
  const ctx = useContext(PreferencesContext);
  if (!ctx) throw new Error("usePreferences must be used inside PreferencesProvider");
  return ctx;
}
