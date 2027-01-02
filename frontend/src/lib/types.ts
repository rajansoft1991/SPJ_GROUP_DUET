import type { Preferences } from "./preferences";

export type Action = "VIEW" | "READ" | "CREATE" | "EDIT" | "DELETE" | "DOWNLOAD" | "PRINT" | "APPROVE" | "IMPORT";

export const ACTIONS: Action[] = ["VIEW", "READ", "CREATE", "EDIT", "DELETE", "DOWNLOAD", "PRINT", "APPROVE", "IMPORT"];

export type Profile = {
  id: string;
  email: string;
  fullName: string;
  phone: string | null;
  isSuperAdmin: boolean;
  mustChangePassword: boolean;
  passwordChangedAt: string;
  lastLoginAt: string | null;
  defaultCompanyId: string | null;
  preferences: Partial<Preferences>;
  mfaEnabled: boolean;
  mfaRequired: boolean;
  /** Two-step sign-in is required but not set up yet: only the setup page works. */
  mfaSetupRequired: boolean;
};

export type Branch = {
  id: string;
  code: string;
  name: string;
  kind: BranchKind;
  /** Types of business mapped to the branch. Empty: not ready for business entries. */
  types: string[];
  /** A grant names this branch, its company or its group. False when only a category,
   * sub-category or type grant reaches it (needs an access review; see docs/OPERATIONAL_VIEWS.md). */
  scoped: boolean;
};
export type BranchKind = "head_office" | "branch" | "plant" | "warehouse" | "store" | "office";

export type TypePath = {
  categoryId: string;
  category: string;
  subCategoryId: string;
  subCategory: string;
  typeId: string;
  type: string;
  primary: boolean;
};

export type GrantLevel = "platform" | "group" | "category" | "subCategory" | "type" | "company" | "branch";
export type Grant = { role: string; level: GrantLevel; at: string };

export type Company = {
  id: string;
  code: string;
  name: string;
  legalName: string;
  currency: string;
  /** Month (1-12) the company's financial year starts in; list presets count quarters from it. */
  fiscalYearStart: number;
  groupId: string;
  group: string;
  types: TypePath[];
  branches: Branch[];
  allBranches: boolean;
  /** Company-wide access through a company or group grant (or super admin). */
  scopedAll: boolean;
  grants: Grant[];
};

export type MeResponse = { user: Profile; companies: Company[] };

/** Stable business-master group. A type id alone does not choose one of these. */
export type BusinessGroupKey = "shared" | "petroleum" | "distribution" | "ht" | "warehousing";

/** One explicit type-to-group row. Labels are not part of the mapping. */
export type BusinessMenuMapping = {
  typeId: string;
  group: "petroleum" | "distribution" | "ht" | "warehousing";
  setup?: "fixed" | "moving";
  /** Installed module code, when the group depends on one. Omitted when no such module exists. */
  module?: string;
};

/** Read-only business-master mapping for the signed-in company. */
export type BusinessMenuContract = {
  status: "ready" | "unavailable";
  reason?: string;
  mappings: BusinessMenuMapping[];
  /** Effective module codes for each company type id. */
  typeModules?: Record<string, string[]>;
};

export type PermissionsResponse = {
  company: Company;
  version: string;
  superAdmin: boolean;
  /** Holds company settings at the group itself: may open the group setup. */
  groupAdmin: boolean;
  modules: string[];
  /** Present when the permissions response includes the business-master mapping. */
  businessMenus?: BusinessMenuContract;
  permissions: Record<string, Action[]>;
  branchPermissions: Record<string, Record<string, Action[]>>;
  /** The same rights counting only grants whose place is stated (company, group, branch, user exception). */
  scopedPermissions: Record<string, Action[]>;
  scopedBranchPermissions: Record<string, Record<string, Action[]>>;
  // Rights from grants narrowed by type of business: branch id -> type id -> screen -> actions
  // (B05 CR1). Also merged into branchPermissions; the server checks each record's own type.
  branchTypePermissions?: Record<string, Record<string, Record<string, Action[]>>>;
  /** Screens where the user sees only the records they created. */
  ownOnly?: string[];
  /** The server's operational scope mode (OPERATIONAL_SCOPE): "off" unless an administrator enforces it. */
  operationalScope?: "off" | "enforce";
};

export type SessionInfo = {
  id: string;
  userAgent: string | null;
  ip: string | null;
  createdAt: string;
  lastUsedAt: string;
  current: boolean;
};

export const LEVEL_LABEL: Record<GrantLevel, string> = {
  platform: "Platform",
  group: "Group",
  category: "Category",
  subCategory: "Sub-category",
  type: "Type of business",
  company: "Company",
  branch: "Branch",
};

export const BRANCH_KIND_LABEL: Record<BranchKind, string> = {
  head_office: "Head office",
  branch: "Branch",
  plant: "Plant",
  warehouse: "Warehouse",
  store: "Store",
  office: "Office",
};

/** GET /me/navigation: enabled modules and branch locations of the companies /me returns (views 08, 09). */
export type NavModule = { code: string; name: string };
export type NavBranchPlace = { id: string; locationId: string; locationCode: string; location: string };
export type NavCompany = { id: string; modules: NavModule[]; branches: NavBranchPlace[] };
export type NavigationResponse = { companies: NavCompany[] };
