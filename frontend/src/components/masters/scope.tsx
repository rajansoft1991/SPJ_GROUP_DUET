"use client";

import { createContext, useContext } from "react";
import { CompanyContext } from "@/components/shell/context";
import type { Action } from "@/lib/types";

export type GroupMastersValue = {
  groupId: string;
  name: string;
  permissions: Record<string, Action[]>;
};

export const GroupMastersContext = createContext<GroupMastersValue | null>(null);

export type MasterScope = {
  key: string;
  base: string;
  href: (path: string) => string;
  permissions: Record<string, Action[]>;
  title: string;
  /** True when a company is chosen. Item linking needs a company. */
  inCompany: boolean;
};

/** Company masters keep the company URL. Group masters open with no company, branch or year. */
export function useMasterScope(): MasterScope {
  const group = useContext(GroupMastersContext);
  const company = useContext(CompanyContext);
  if (group) {
    return {
      key: group.groupId,
      base: `/g/${group.groupId}/masters`,
      href: (path) => `/g/${group.groupId}/${path}`,
      permissions: group.permissions,
      title: group.name,
      inCompany: false,
    };
  }
  if (company) {
    return {
      key: company.companyId,
      base: `/c/${company.companyId}/masters`,
      href: company.href,
      permissions: company.perms.permissions,
      title: company.company.name,
      inCompany: true,
    };
  }
  throw new Error("useMasterScope must be used inside a company or a group master");
}
