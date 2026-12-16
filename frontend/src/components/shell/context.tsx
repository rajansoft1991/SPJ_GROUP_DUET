"use client";

import { createContext, useContext } from "react";
import type { MenuGroup } from "@/lib/menu";
import type { MenuStyle } from "@/lib/navigation";
import type { OperationalContext, Pending, ScopeMode } from "@/lib/operational-context";
import type { Company, MeResponse, PermissionsResponse } from "@/lib/types";

export type CompanyContextValue = {
  companyId: string;
  company: Company;
  perms: PermissionsResponse;
  me: MeResponse;
  /** The Modules menu the user may see (whatever menu style is shown; see useNav). */
  menu: MenuGroup[];
  /** Working branch, sent as X-Branch-ID. null = company level for a user with company-wide
   * access; for a branch-limited user null means no branch is chosen yet (see pending), never
   * "all branches". */
  branchId: string | null;
  setBranchId: (id: string | null) => void;
  /** Working line of business (type of business) at the branch, or null when none is chosen.
   * Forms start new entries with it; it never replaces the type of an existing document. */
  typeId: string | null;
  /** The whole operational context, as the selector (views 04, 05, 07) sets it. */
  operational: OperationalContext;
  setOperational: (ctx: OperationalContext) => void;
  /** What must still be chosen before business entries: a branch, or the line of business. */
  pending: Pending;
  /** The server's operational scope mode: "enforce" refuses entries that break the rule, "off"
   * (compatibility mode, the default) still accepts them. */
  operationalScope: ScopeMode;
  /** Set when a remembered choice had to be dropped (access or mapping changed). */
  contextNotice: string | null;
  dismissContextNotice: () => void;
  /** Builds a link inside the current company, e.g. href("sales/invoices"). */
  href: (path: string) => string;
};

export const CompanyContext = createContext<CompanyContextValue | null>(null);

export function useCompany() {
  const ctx = useContext(CompanyContext);
  if (!ctx) throw new Error("useCompany must be used inside the app shell");
  return ctx;
}

export type ShellUI = {
  mobileNavOpen: boolean;
  setMobileNavOpen: (open: boolean) => void;
  customizerOpen: boolean;
  setCustomizerOpen: (open: boolean) => void;
  paletteOpen: boolean;
  setPaletteOpen: (open: boolean) => void;
};

export const ShellContext = createContext<ShellUI | null>(null);

export function useShell() {
  const ctx = useContext(ShellContext);
  if (!ctx) throw new Error("useShell must be used inside the app shell");
  return ctx;
}

/**
 * The menu style shown (Business or Modules) and the menu it gives. Kept apart from the company
 * context on purpose: switching style re-renders only the navigation, never an open page or form.
 */
export type NavValue = {
  style: MenuStyle;
  /** False until the user picks a style themselves (then the default, Modules, is shown). */
  chosen: boolean;
  setStyle: (style: MenuStyle) => void;
  /** The groups of the style shown, already limited to what the user may open. */
  menu: MenuGroup[];
};

export const NavContext = createContext<NavValue | null>(null);

export function useNav() {
  const ctx = useContext(NavContext);
  if (!ctx) throw new Error("useNav must be used inside the app shell");
  return ctx;
}
