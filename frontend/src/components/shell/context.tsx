"use client";

import { createContext, useContext } from "react";
import type { MenuGroup } from "@/lib/menu";
import type { OperationalContext } from "@/lib/operational-context";
import type { Company, MeResponse, PermissionsResponse } from "@/lib/types";

export type CompanyContextValue = {
  companyId: string;
  company: Company;
  perms: PermissionsResponse;
  me: MeResponse;
  menu: MenuGroup[];
  /** Working branch, sent as X-Branch-ID. null = all branches (company-wide access only). */
  branchId: string | null;
  setBranchId: (id: string | null) => void;
  /** Working line of business (type of business) at the branch, or null when none is chosen.
   * Forms start new entries with it; it never replaces the type of an existing document. */
  typeId: string | null;
  /** The whole operational context, as the selector (views 04, 05, 07) sets it. */
  operational: OperationalContext;
  setOperational: (ctx: OperationalContext) => void;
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
