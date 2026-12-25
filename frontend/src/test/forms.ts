/**
 * What the server answers for the entry forms' options and sources, built from the synthetic world.
 * Rights per branch are given explicitly, as the server works them out. Synthetic data only.
 */
import type { Action, Company, PermissionsResponse } from "@/lib/types";
import { perms } from "./world";

export type Rights = Record<string, Action[]>; // branch id → actions on the resource

const today = "2026-12-15";
const states = [
  { code: "20", name: "Jharkhand" },
  { code: "10", name: "Bihar" },
];

/** Options of invoices, bills and orders. */
export function docOptions(c: Company, rights: Rights, enforced = true) {
  return {
    branches: c.branches.map((b) => ({
      id: b.id, code: b.code, name: b.name, stateCode: "20",
      canCreate: !!rights[b.id]?.includes("CREATE"), canEdit: !!rights[b.id]?.includes("EDIT"), types: b.types ?? [],
    })),
    businessTypes: c.types.map((t) => ({ id: t.typeId, name: t.type, subCategory: t.subCategory, category: t.category, primary: t.primary })),
    enforced, states, gstRates: ["0.00", "5.00", "18.00"], today,
  };
}

/**
 * As the server answers options: branches where the user may neither make nor edit the entry are
 * left out (sales/invoices.go and the other options handlers), so a lost branch has no row at all.
 */
export function offered<O extends { branches: { canCreate: boolean; canEdit: boolean }[] }>(o: O): O {
  return { ...o, branches: o.branches.filter((b) => b.canCreate || b.canEdit) };
}

const plainBranches = (c: Company, rights: Rights) =>
  c.branches.map((b) => ({
    id: b.id, code: b.code, name: b.name, stateCode: "20", hasGstin: true,
    canCreate: !!rights[b.id]?.includes("CREATE"), canEdit: !!rights[b.id]?.includes("EDIT"),
  }));

export function journalOptions(c: Company, rights: Rights) {
  return {
    branches: plainBranches(c, rights),
    accounts: [
      { id: "a-cash", code: "1001", name: "Cash", group: "g", groupName: "Cash", nature: "asset", postable: true },
      { id: "a-freight", code: "5001", name: "Freight", group: "g", groupName: "Expenses", nature: "expense", postable: true },
      { id: "a-bank", code: "1101", name: "Synthetic Bank", group: "cash_bank", groupName: "Cash and bank", nature: "asset", postable: true },
      { id: "a-recv", code: "1200", name: "Trade receivables", group: "current_assets", groupName: "Current assets", nature: "asset", partyType: "customer", postable: true },
    ],
    today,
  };
}

export function paymentOptions(c: Company, rights: Rights) {
  return {
    branches: plainBranches(c, rights),
    accounts: [{ id: "a-cash", code: "1001", name: "Cash", cash: true }],
    modes: [{ value: "cash", label: "Cash" }, { value: "transfer", label: "Bank transfer" }],
    today,
    tdsSections: [],
  };
}

export function stockOptions(c: Company, rights: Rights) {
  return {
    branches: plainBranches(c, rights),
    toBranches: plainBranches(c, rights),
    reasons: [{ value: "damage", label: "Damage" }],
    states,
    today,
  };
}

export const noteSource = {
  id: "inv-src", number: "SI/1", date: "2026-12-01", branch: "Palamu", branchId: "b-pl",
  party: { name: "Test Customer", gstin: "", stateCode: "20", state: "Jharkhand" },
  placeOfSupply: "20", placeOfSupplyName: "Jharkhand", supplyType: "intra", reverseCharge: false,
  lines: [
    { lineNo: 1, itemId: "i1", description: "Urea 45kg", hsn: "3102", unit: "BAG", quantity: "10", rate: "266.50", discountPct: "0", gstRate: "5.00", taxable: "2665.00", returnLeft: "10", creditLeft: "2665.00" },
    { lineNo: 2, itemId: "i2", description: "DAP 50kg", hsn: "3105", unit: "BAG", quantity: "5", rate: "1350.00", discountPct: "0", gstRate: "5.00", taxable: "6750.00", returnLeft: "5", creditLeft: "6750.00" },
  ],
  reasons: { return: "Goods returned", price: "Price corrected", other: "Other" },
  today,
};

export const orderSource = {
  id: "po-src", number: "PO/1", date: "2026-12-01", branch: "Palamu", branchId: "b-pl",
  supplier: { name: "Test Supplier", gstin: "", stateCode: "20", state: "Jharkhand" },
  lines: [
    { lineNo: 1, itemId: "i1", description: "Urea 45kg", hsn: "3102", unit: "BAG", ordered: "10", received: "0", left: "10", rate: "266.50" },
    { lineNo: 2, itemId: "i2", description: "DAP 50kg", hsn: "3105", unit: "BAG", ordered: "5", received: "0", left: "5", rate: "1350.00" },
  ],
  today,
};

/** Permissions with the given rights on one resource per branch, stated by branch grants. */
export function branchRights(c: Company, resource: string, rights: Rights, extra: Partial<PermissionsResponse> = {}) {
  const byBranch: Record<string, Record<string, Action[]>> = {};
  for (const [b, acts] of Object.entries(rights)) byBranch[b] = { [resource]: acts };
  return perms(c, {
    modules: ["sales", "purchase", "finance", "inventory"],
    permissions: {},
    branchPermissions: byBranch,
    scopedPermissions: {},
    scopedBranchPermissions: byBranch,
    ...extra,
  });
}
