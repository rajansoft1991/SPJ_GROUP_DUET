/**
 * Synthetic companies, branches and types for component tests (no real data). Ids are fixed
 * strings so equal names and codes under different identities stay apart.
 */
import { useState } from "react";
import { CompanyContext, type CompanyContextValue } from "@/components/shell/context";
import type { OperationalContext } from "@/lib/operational-context";
import type { Branch, Company, MeResponse, PermissionsResponse, Profile, TypePath } from "@/lib/types";

const fert = { categoryId: "cat-agri", category: "Agri Inputs", subCategoryId: "sub-fert", subCategory: "Fertilizer" };
const cem = { categoryId: "cat-cons", category: "Construction", subCategoryId: "sub-cem", subCategory: "Cement" };

export const T = {
  mfms: { ...fert, typeId: "t-mfms", type: "Fertilizer Wholesale MFMS", primary: false },
  fret: { ...fert, typeId: "t-fret", type: "Fertilizer Retail", primary: true },
  cement: { ...cem, typeId: "t-cem", type: "Cement Dealership", primary: false },
  tradeF: { ...fert, typeId: "t-trade-f", type: "Trading", primary: false },
  tradeC: { ...cem, typeId: "t-trade-c", type: "Trading", primary: false },
} satisfies Record<string, TypePath>;

export function branch(id: string, code: string, name: string, types: string[], scoped = true, kind: Branch["kind"] = "branch"): Branch {
  return { id, code, name, kind, types, scoped };
}

export function company(id: string, code: string, name: string, types: TypePath[], branches: Branch[], wide = true): Company {
  return {
    id, code, name, legalName: name + " Pvt Ltd", currency: "INR", fiscalYearStart: 4, groupId: "g1", group: "SPJ GROUP",
    types: types.map((t) => ({ ...t })), branches, allBranches: wide, scopedAll: wide, grants: [],
  };
}

export const user = (id = "u1"): Profile =>
  ({ id, email: `${id}@test.invalid`, fullName: "Test User", phone: null, isSuperAdmin: false, mustChangePassword: false,
     passwordChangedAt: "", lastLoginAt: null, defaultCompanyId: null, preferences: {}, mfaEnabled: false, mfaRequired: false }) as Profile;

export const me = (companies: Company[], id = "u1"): MeResponse => ({ user: user(id), companies });

export function perms(c: Company, extra: Partial<PermissionsResponse> = {}): PermissionsResponse {
  return {
    company: c, version: "1", superAdmin: false, groupAdmin: false, modules: ["sales", "purchase"],
    permissions: {}, branchPermissions: {}, scopedPermissions: {}, scopedBranchPermissions: {}, operationalScope: "enforce", ...extra,
  } as PermissionsResponse;
}

/** The standard world: SDFA with six branches, SDCT with a second "Palamu", DANB with none. */
export function world(opts: { wide?: boolean } = {}) {
  const wide = opts.wide ?? true;
  const sdfa = company("c-sdfa", "SDFA", "Sri Durga Fertilizer Agency", [T.fret, T.mfms, T.cement, T.tradeF, T.tradeC], [
    branch("b-pl", "OVPL", "Palamu", [T.mfms.typeId, T.fret.typeId]),
    branch("b-pc", "OVPC", "Palamu Cement", [T.cement.typeId]),
    branch("b-rn", "OVRN", "Ranchi", [T.mfms.typeId]),
    branch("b-gw", "OVGW", "Garhwa", []),
    branch("b-ho", "SDFAH", "Head office", [], true, "head_office"),
  ], wide);
  const sdct = company("c-sdct", "SDCT", "Sri Durga Cement Traders", [T.cement, T.mfms], [branch("b-p2", "OVP2", "Palamu", [T.mfms.typeId])], wide);
  const danb = company("c-danb", "DANB", "Durga Agro No Branch", [T.mfms], [], wide);
  return { sdfa, sdct, danb };
}

/** Renders children inside a company context that the selector can change, and shows it. */
export function Harness({
  m, companyId, initial, onSet, children, extra,
}: {
  m: MeResponse;
  companyId: string;
  initial: OperationalContext;
  onSet?: (c: OperationalContext) => void;
  children: React.ReactNode;
  extra?: Partial<CompanyContextValue>;
}) {
  const c = m.companies.find((x) => x.id === companyId)!;
  const [operational, setOp] = useState(initial);
  const value: CompanyContextValue = {
    companyId, company: c, perms: perms(c), me: m, menu: [],
    branchId: operational.branchId, typeId: operational.typeId, operational,
    setBranchId: (id) => setOp({ ...operational, branchId: id, typeId: null }),
    setOperational: (ctx) => { setOp(ctx); onSet?.(ctx); },
    contextNotice: null, dismissContextNotice: () => {}, href: (p) => `/c/${companyId}/${p}`,
    pending: null, operationalScope: "enforce",
    ...extra,
  } as CompanyContextValue;
  return (
    <CompanyContext.Provider value={value}>
      {children}
      <output data-testid="ctx">{JSON.stringify({ companyId: operational.companyId, branchId: operational.branchId, typeId: operational.typeId })}</output>
    </CompanyContext.Provider>
  );
}
