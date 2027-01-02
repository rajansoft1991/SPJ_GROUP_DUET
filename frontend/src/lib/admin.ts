"use client";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { api } from "./api";
import type { EInvoiceSecret, EInvoiceSettings } from "./einvoice";
import type { EWayBillSettings } from "./ewaybill";
import type { Action, Branch, BranchKind, TypePath } from "./types";
import { useCompany } from "@/components/shell/context";

// Types of the /c/{companyId}/admin API.

export type Level = "group" | "category" | "subCategory" | "type" | "company" | "branch";

export const LEVEL_NAME: Record<Level, string> = {
  group: "Whole group",
  category: "Business category",
  subCategory: "Sub-category",
  type: "Type of business",
  company: "Company",
  branch: "Branch",
};

export type AdminGrant = {
  types?: string[];
  id: string;
  roleId: string;
  role: string;
  level: Level;
  targetId: string;
  at: string;
  path: string;
  validFrom: string;
  validTo: string | null;
  active: boolean;
  grantedBy: string | null;
  grantedAt: string;
  canRevoke: boolean;
};

export type AdminUser = {
  id: string;
  email: string;
  fullName: string;
  status: "active" | "locked" | "disabled";
  superAdmin: boolean;
  mustChangePassword: boolean;
  mfaEnabled: boolean;
  mfaRequired: boolean;
  /** An admin role makes two-step sign-in compulsory, whatever mfaRequired says. */
  mfaRequiredByRole: boolean;
  invitePending: boolean;
  lastLoginAt: string | null;
  createdAt: string;
  overrides: number;
  self: boolean;
  grants: AdminGrant[];
};

export type UsersResponse = { users: AdminUser[]; canInvite: boolean; canEdit: boolean; canManageStatus: boolean };

export type Override = {
  resource: string;
  resourceName: string;
  module: string;
  action: Action;
  effect: "allow" | "deny";
  reason: string;
  expiresOn: string | null;
  grantedBy: string | null;
  grantedAt: string;
};

export type Effective = {
  modules: string[];
  permissions: Record<string, Action[]>;
  branchPermissions: Record<string, Record<string, Action[]>>;
  ownOnly?: string[];
  branches: Branch[];
  allBranches: boolean;
};

export type UserDetail = {
  denyOnly?: boolean;
  user: AdminUser;
  overrides: Override[];
  effective: Effective | null;
  canEdit: boolean;
  canManageStatus: boolean;
};

export type GrantTarget = { level: Level; id: string; name: string; path: string; allowed: boolean };
export type RoleOption = { id: string; name: string; description: string; scope: RoleScope; allowedAt: string[] };
export type GrantOptions = { businessTypes?: Pick<GrantTarget, "id" | "name" | "path">[]; targets: GrantTarget[]; roles: RoleOption[] };

export type RoleScope = "template" | "group" | "company";

export type RoleRow = {
  id: string;
  code: string;
  name: string;
  description: string;
  system: boolean;
  scope: RoleScope;
  permissions: number;
  users: number;
  canEdit: boolean;
  canDelete: boolean;
  readOnlyReason?: string;
};

export type RolesResponse = { roles: RoleRow[]; canCreate: boolean };

export type MatrixResource = { code: string; name: string; supported: Action[]; granted: Action[]; grantable: Action[] };
export type MatrixModule = { code: string; name: string; enabled: boolean; resources: MatrixResource[] };
export type RoleDetail = { role: RoleRow; modules: MatrixModule[]; limits: ApprovalLimit[]; own: OwnRecords[] };
// The most a role lets its holders approve on a screen; maxAmount null means no limit.
export type ApprovalLimit = { resource: string; label: string; canApprove: boolean; maxAmount: string | null; canSet: boolean; editorMax: string | null };

/** A document screen the role can grant for the records its holders created only. */
export type OwnRecords = { resource: string; label: string; canView: boolean; own: boolean };

export type Address = { line1: string; line2: string; city: string; state: string; postalCode: string };
export type BranchRow = {
  id: string;
  code: string;
  name: string;
  kind: BranchKind;
  address: Address;
  gstin: string;
  isActive: boolean;
  users: number;
  /** Always empty after G7: a location belongs to one company. Kept so older screens still parse. */
  sharedWith: string[];
  /** Types of business this company runs at the branch. */
  types: BranchType[];
  /** DUET-FIX 13: set when the branch's numbers cannot be reported to the GST portal (its code starts with 0). */
  eDocumentNote?: string;
  /** DUET-FIX 14: Branch All Billing. */
  billingEnabled?: boolean;
  /** Duet D2.4: the branch's Allow Negative Stock switch, off by default. */
  allowNegativeStock?: boolean;
};
export type BranchType = { id: string; name: string };
export type BranchesResponse = {
  branches: BranchRow[];
  /** The company's types of business, to choose from for each branch. */
  companyTypes: BranchType[];
  canCreate: boolean;
  canEdit: boolean;
  /** Whether the caller may give or take away the head office designation. */
  canDesignate: boolean;
  /** Whether entries at a branch need a ticked business (the operational scope rule is enforced). */
  businessRuleEnforced: boolean;
};

export type ModuleRow = { code: string; name: string; enabled: boolean; inherited: boolean; override: boolean | null; sources: string[] };
export type CostingMethod = "weighted_average" | "fifo";

export const COSTING_LABEL: Record<CostingMethod, string> = { weighted_average: "Weighted average", fifo: "FIFO (first in, first out)" };

export type CompanySettings = {
  company: {
    id: string;
    code: string;
    legalName: string;
    shortName: string;
    taxId: string | null;
    currency: string;
    fiscalYearStart: number;
    status: string;
    group: string;
    createdAt: string;
    costingMethod: CostingMethod;
    /** DUET-FIX 14: Company All Billing. */
    billingEnabled?: boolean;
    /** Duet D2.4: the company's Allow Negative Stock switch, off by default. */
    allowNegativeStock?: boolean;
  };
  types: TypePath[];
  modules: ModuleRow[];
  einvoice: { settings: EInvoiceSettings; secrets: { clientSecret: EInvoiceSecret; password: EInvoiceSecret } };
  ewaybill: { settings: EWayBillSettings; secrets: { clientSecret: EInvoiceSecret; password: EInvoiceSecret } };
  canEdit: boolean;
  canManageModules: boolean;
  negativeStock: NegativeStockSettings;
};

export type ChannelSettings = {
  email: { enabled: boolean; host: string; port: number; user: string; from: string; passwordSet: boolean };
  sms: { enabled: boolean; provider: string; sender: string; apiUrl: string; apiKeySet: boolean };
  whatsapp: { enabled: boolean; provider: string; phoneNumberId: string; apiUrl: string; tokenSet: boolean };
  canEdit: boolean;
};

export type NegativeStockSettings = {
  branches: { id: string; code: string; name: string; types: { id: string; name: string }[] }[];
  exemptions: { branchId: string; typeId: string }[];
};

export type GroupModule = { code: string; name: string };
export type GroupType = {
  id: string;
  code: string;
  name: string;
  sortOrder: number;
  /** Changes to the sub-category's list: true adds, false removes. */
  modules: Record<string, boolean>;
  enabled: string[];
  companies: number;
};
export type GroupSubCategory = { id: string; code: string; name: string; sortOrder: number; modules: Record<string, boolean>; types: GroupType[] };
export type GroupCategory = { id: string; code: string; name: string; sortOrder: number; modules: string[]; subCategories: GroupSubCategory[] };
export type GroupCompany = {
  id: string;
  code: string;
  shortName: string;
  legalName: string;
  taxId: string | null;
  status: "active" | "inactive";
  branches: number;
  types: { id: string; name: string; primary: boolean }[];
  modules: string[];
  locations: { id: string; name: string; kind: BranchKind; isActive: boolean; types: string[] }[];
};
/**
 * A branch location of the group. Each belongs to one company (G7): companyId names it, or is null
 * while the location is unassigned. Two companies at one address keep separate locations.
 */
export type GroupLocation = {
  id: string;
  companyId: string | null;
  code: string;
  name: string;
  address: Address;
  companies: { companyId: string; shortName: string; branchId: string; kind: BranchKind; isActive: boolean; types: string[] }[];
};
export type GroupSetup = {
  group: { id: string; code: string; name: string };
  categories: GroupCategory[];
  companies: GroupCompany[];
  locations: GroupLocation[];
  modules: GroupModule[];
  canEdit: boolean;
  current: string;
};
export type NodeLevel = "category" | "subCategory" | "type";

export type AuditEntry = {
  id: number;
  at: string;
  action: string;
  entity: string | null;
  entityId: string | null;
  ip: string | null;
  userAgent: string | null;
  details: Record<string, unknown>;
  userName: string | null;
  userEmail: string | null;
  result?: "success" | "failed" | "refused" | "unknown";
  requestId?: string | null;
};
export type AuditResponse = { entries: AuditEntry[]; nextBefore: number | null };

export const targetKey = (t: { level: Level; id: string }) => `${t.level}:${t.id}`;

/** Reads one admin endpoint of the current company. */
export function useAdmin<T>(path: string, enabled = true) {
  const { companyId } = useCompany();
  return useQuery({
    queryKey: ["admin", companyId, path],
    queryFn: ({ signal }) => api<T>(`/c/${companyId}/admin/${path}`, { signal }),
    enabled,
  });
}

/** Calls an admin endpoint of the current company and, on success, refreshes what it changes. */
export function useAdminCall() {
  const { companyId } = useCompany();
  const qc = useQueryClient();
  const call = useCallback(
    <T,>(path: string, method: "POST" | "PUT" | "DELETE", body?: unknown) =>
      api<T>(`/c/${companyId}/admin/${path}`, { method, body }),
    [companyId],
  );
  /** Admin lists, plus the signed-in user's own view when the change can affect it. */
  const refresh = useCallback(
    (alsoSession = false) => {
      qc.invalidateQueries({ queryKey: ["admin", companyId] });
      if (alsoSession) {
        qc.invalidateQueries({ queryKey: ["permissions", companyId] });
        qc.invalidateQueries({ queryKey: ["me"] });
      }
    },
    [qc, companyId],
  );
  return { call, refresh };
}
