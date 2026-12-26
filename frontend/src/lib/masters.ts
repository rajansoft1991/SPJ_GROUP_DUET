"use client";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { api } from "./api";
import { useMasterScope } from "@/components/masters/scope";

// Types of the /c/{companyId}/masters API (MASTER-02: group masters).

/** What the signed-in user may do with a group master. Changing one needs the right given at the group. */
export type MasterRights = { view: boolean; create: boolean; edit: boolean };

export type MasterCard = {
  key: string;
  title: string;
  path: string;
  /** Available for new use. */
  active: number;
  /** Made inactive themselves. */
  inactive: number;
  /** Active themselves, but their parent product group or unit is inactive (UM-01 masters only). */
  blocked?: number;
  can: MasterRights;
};

export type MasterDashboard = {
  group: { id: string; name: string; companies: number };
  masters: MasterCard[];
};

export type UnitOfMeasure = {
  id: string;
  code: string;
  name: string;
  sortOrder: number;
  active: boolean;
  /** Items of this company that use the unit (other companies' items are not counted here). */
  items: number;
  updatedAt: string | null;
  /** Goes up by one with each change; a change names the version it was made from. */
  version: number;
} & UnitDefinition;

/**
 * UM-02: what a unit measures. A null dimension is unknown: nothing is guessed from a code or name.
 * The factor is exact text, never a float: how many of the dimension's base one unit is.
 */
export type UnitDefinition = {
  dimension: Dimension | null;
  baseFactor: string | null;
  /** 0 to 3, or null for today's limit of three decimals. */
  decimals: number | null;
  /** The project's own definition of a seeded unit, not set by a person. */
  standard: boolean;
  /** Items in every company of the group, and packing sizes, that use the unit. */
  groupItems: number;
  packs: number;
  /** A known dimension and factor that can no longer change because the unit is used. */
  locked: boolean;
};

export type Dimension = "mass" | "volume" | "length" | "area" | "count";

/** Each dimension, with the base its factor counts in. */
export const DIMENSIONS: { value: Dimension; label: string; base: string }[] = [
  { value: "mass", label: "Mass", base: "kg" },
  { value: "volume", label: "Volume", base: "L" },
  { value: "length", label: "Length", base: "m" },
  { value: "area", label: "Area", base: "m²" },
  { value: "count", label: "Count", base: "NOS" },
];

export function dimensionOf(d: Dimension | null | undefined) {
  return DIMENSIONS.find((x) => x.value === d) ?? null;
}

/**
 * The exact product of two plain decimals ("0.05" × "1000" = "50"), with BigInt and never a float,
 * in its shortest form. Null when either is not a plain decimal.
 */
export function exactProduct(a: string, b: string): string | null {
  const parse = (x: string) => {
    const m = /^([0-9]+)(?:\.([0-9]+))?$/.exec(x.trim());
    return m
      ? { n: BigInt(m[1] + (m[2] ?? "")), scale: (m[2] ?? "").length }
      : null;
  };
  const x = parse(a),
    y = parse(b);
  if (!x || !y) return null;
  const digits = (x.n * y.n).toString().padStart(x.scale + y.scale + 1, "0");
  const cut = digits.length - (x.scale + y.scale);
  const whole = digits.slice(0, cut).replace(/^0+(?=\d)/, "");
  const frac = digits.slice(cut).replace(/0+$/, "");
  return frac ? `${whole}.${frac}` : whole;
}

/** Why a base factor cannot be used, or null: above 0, up to 18 whole digits and 12 decimals, never rounded. */
export function baseFactorProblem(raw: string): string | null {
  const s = raw.trim();
  if (!/^[0-9]{1,18}(\.[0-9]{1,12})?$/.test(s) || !/[1-9]/.test(s))
    return "Enter a number above 0 with up to 12 decimals, like 50 or 0.001.";
  return null;
}

/** A unit as it is now: the answer to a change, and the details of a 409 when someone changed it first. */
export type UnitState = {
  id: string;
  code: string;
  name: string;
  active: boolean;
  version: number;
} & Partial<UnitDefinition>;

export type UnitsResponse = { units: UnitOfMeasure[]; can: MasterRights };

export type UnitStatus = "active" | "inactive" | "all";

export type UnitHistoryEntry = {
  at: string;
  action: string;
  details: Record<string, unknown>;
  userName: string | null;
  company: string | null;
};

export const UNIT_ACTION: Record<string, string> = {
  "master.uom_created": "Added",
  "master.uom_updated": "Changed",
  "master.uom_deactivated": "Made inactive",
  "master.uom_reactivated": "Made active again",
};

export function useMasters<T>(path: string, enabled = true) {
  const { key, base } = useMasterScope();
  return useQuery({
    queryKey: ["masters", key, path],
    queryFn: ({ signal }) => api<T>(`${base}/${path}`, { signal }),
    enabled,
  });
}

/** Calls a masters endpoint of the current company or group and refreshes the master lists and item forms. */
export function useMastersCall() {
  const { key, base, inCompany } = useMasterScope();
  const qc = useQueryClient();
  const call = useCallback(
    <T>(path: string, method: "POST" | "PUT", body?: unknown) =>
      api<T>(`${base}/${path}`, { method, body }),
    [base],
  );
  const refresh = useCallback(() => {
    qc.invalidateQueries({ queryKey: ["masters", key] });
    // The item form lists the active units.
    if (inCompany) qc.invalidateQueries({ queryKey: ["inventory", key] });
  }, [qc, key, inCompany]);
  return { call, refresh };
}

/**
 * Everything one history or audit entry of a unit changed, in words, in a fixed order: the name,
 * then the status. An entry that renamed a unit and changed its status in one save (written by this
 * version, or an older entry that only named the status in its action) lists both.
 */
export function unitChanges(
  action: string,
  details: Record<string, unknown>,
): string[] {
  if (action === "master.uom_created")
    return [`added as ${String(details.name ?? "")}`];
  const parts: string[] = [];
  const name = details.name as { from?: unknown; to?: unknown } | undefined;
  if (name && typeof name === "object")
    parts.push(
      `renamed from ${String(name.from ?? "")} to ${String(name.to ?? "")}`,
    );
  const active = details.active as { from?: unknown; to?: unknown } | undefined;
  const nowActive =
    active && typeof active === "object" && active.from !== active.to
      ? !!active.to
      : action === "master.uom_deactivated"
        ? false
        : action === "master.uom_reactivated"
          ? true
          : null;
  if (nowActive !== null)
    parts.push(nowActive ? "made active again" : "made inactive");
  const dim = details.dimension as { from?: unknown; to?: unknown } | undefined;
  const factor = details.baseFactor as
    | { from?: unknown; to?: unknown }
    | undefined;
  if (dim && typeof dim === "object") {
    const words = (d: unknown, f: unknown) => {
      const x = dimensionOf(d as Dimension);
      return x
        ? `${x.label.toLowerCase()} (1 = ${String(f ?? "")} ${x.base})`
        : "unknown";
    };
    parts.push(
      `measure changed from ${words(dim.from, factor?.from)} to ${words(dim.to, factor?.to)}`,
    );
  }
  const dec = details.decimals as { from?: unknown; to?: unknown } | undefined;
  if (dec && typeof dec === "object") {
    const words = (v: unknown) =>
      v === null || v === undefined ? "not set" : String(v);
    parts.push(`decimals changed from ${words(dec.from)} to ${words(dec.to)}`);
  }
  return parts;
}

/**
 * Why a unit code cannot be used, or null when it can. The code is only put in capitals; nothing
 * is removed or cut, so KG25 is refused rather than turned into KG.
 */
export function unitCodeProblem(
  raw: string,
  submitted: boolean,
): string | null {
  const code = raw.trim().toUpperCase();
  if (/[^A-Z]/.test(code))
    return "Use only the letters A to Z, no digits, spaces or punctuation. The code cannot change later.";
  if (!submitted) return null;
  if (code.length < 2 || code.length > 8)
    return code
      ? `Use 2 to 8 letters; this has ${code.length}.`
      : "Enter 2 to 8 capital letters, such as KGS.";
  return null;
}

// ---- UM-01: product reference masters ----

/** The shape of a UM-01 master: code and name only, with a parent product group, or a pack. */
export type CatalogueKind = "plain" | "sub" | "pack";

export type CatalogueSpec = {
  /** Path below /masters, and the dashboard card key. */
  key: string;
  /** Permission screen. */
  resource: string;
  /** Audit entity: actions are master.{entity}_created and so on. */
  entity: string;
  title: string;
  /** One entry, in a sentence: "product group". */
  noun: string;
  description: string;
  kind: CatalogueKind;
};

export const CATALOGUES: CatalogueSpec[] = [
  {
    key: "product-groups",
    resource: "master.product_group",
    entity: "product_group",
    title: "Product groups",
    noun: "product group",
    kind: "plain",
    description:
      "How products are grouped, the same in every company of the group. Not the Group of Companies.",
  },
  {
    key: "product-sub-groups",
    resource: "master.product_sub_group",
    entity: "product_sub_group",
    title: "Product sub-groups",
    noun: "product sub-group",
    kind: "sub",
    description:
      "Each sub-group sits under exactly one product group of this group of companies.",
  },
  {
    key: "product-categories",
    resource: "master.product_category",
    entity: "product_category",
    title: "Product categories",
    noun: "product category",
    kind: "plain",
    description:
      "A product classification of its own, separate from product groups and from Business Category.",
  },
  {
    key: "manufacturers",
    resource: "master.manufacturer",
    entity: "manufacturer",
    title: "Manufacturers",
    noun: "manufacturer",
    kind: "plain",
    description:
      "Who makes the goods. A manufacturer is not a company, customer, supplier or ledger of yours.",
  },
  {
    key: "packing-sizes",
    resource: "master.packing_size",
    entity: "packing_size",
    title: "Packing sizes",
    noun: "packing size",
    kind: "pack",
    description:
      "Named packs such as a 50 KGS bag or a 500 MLT bottle, in this group's units of measure. Stock is not converted.",
  },
];

export function catalogue(key: string): CatalogueSpec {
  const spec = CATALOGUES.find((c) => c.key === key);
  if (!spec) throw new Error(`unknown master ${key}`);
  return spec;
}

/** Every master screen; View on any one of them opens the Master Dashboard. */
export const MASTER_RESOURCES = [
  "master.uom",
  ...CATALOGUES.map((c) => c.resource),
  "master.product",
  "master.party",
];
// The menu keeps the same list (lib/menu.ts GROUP_MASTER_RESOURCES); a test checks they match.

export type MasterRef = {
  id: string;
  code: string;
  name: string;
  active: boolean;
};

export type CatalogueEntry = {
  id: string;
  code: string;
  name: string;
  active: boolean;
  /** Goes up by one with each change; a change names the version it was made from. */
  version: number;
  createdAt: string;
  updatedAt: string | null;
  /** Product sub-groups only. */
  productGroup?: MasterRef;
  /** Packing sizes only. */
  packKind?: string;
  quantity?: string;
  unit?: string;
  unitName?: string;
  /** Packing sizes only: whether the pack's unit of measure is active. */
  unitActive?: boolean;
  /** Packing sizes only (UM-02): what the unit measures and the pack in that dimension's base; absent when unknown. */
  unitDimension?: Dimension;
  baseQuantity?: string;
  unitDecimals?: number;
  /** Packing sizes only: other packs of the same kind with the same amount, saved before UM-02, kept for review. */
  sameAs?: string[];
  /** May be chosen for new use: active itself, and its parent product group or unit active too. */
  available: boolean;
  /** Why an active entry is not available, when it is not. */
  blockedReason?: string;
};

/** Which entries a UM-01 list shows: available, active but blocked by their parent or unit, inactive, or all. */
export type CatalogueStatus = "active" | "blocked" | "inactive" | "all";

export type CatalogueResponse = {
  entries: CatalogueEntry[];
  total: number;
  page: number;
  pageSize: number;
  can: MasterRights;
};

export const CATALOGUE_PAGE_SIZE = 25;

/** The words for one history entry of a UM-01 master, in a fixed order. */
export function catalogueChanges(
  spec: CatalogueSpec,
  action: string,
  details: Record<string, unknown>,
): string[] {
  const kind = action.slice(`master.${spec.entity}_`.length);
  if (kind === "created") {
    const parts = [`added as ${String(details.name ?? "")}`];
    const pg = details.productGroup as { code?: unknown } | undefined;
    if (pg && typeof pg === "object" && pg.code)
      parts.push(`under ${String(pg.code)}`);
    if (details.quantity)
      parts.push(
        `${String(details.packKind ?? "")} of ${String(details.quantity)} ${String(details.unit ?? "")}`,
      );
    return parts;
  }
  const parts: string[] = [];
  const pair = (key: string) =>
    details[key] as { from?: unknown; to?: unknown } | undefined;
  const name = pair("name");
  if (name && typeof name === "object")
    parts.push(
      `renamed from ${String(name.from ?? "")} to ${String(name.to ?? "")}`,
    );
  const pg = details.productGroup as
    | { from?: { code?: unknown }; to?: { code?: unknown } }
    | undefined;
  if (pg && typeof pg === "object" && pg.from && pg.to)
    parts.push(
      `moved from ${String(pg.from.code ?? "")} to ${String(pg.to.code ?? "")}`,
    );
  for (const [key, label] of [
    ["packKind", "pack"],
    ["quantity", "quantity"],
    ["unit", "unit"],
  ] as const) {
    const p = pair(key);
    if (p && typeof p === "object")
      parts.push(
        `${label} changed from ${String(p.from ?? "")} to ${String(p.to ?? "")}`,
      );
  }
  if (kind === "deactivated") parts.push("made inactive");
  if (kind === "reactivated") parts.push("made active again");
  return parts;
}

/**
 * Why a code cannot be used for a UM-01 master entry, or null when it can. The code is only put in
 * capitals; nothing is removed or cut.
 */
export function entryCodeProblem(
  raw: string,
  submitted: boolean,
): string | null {
  const code = raw.trim().toUpperCase();
  if (/[^A-Z0-9_-]/.test(code))
    return "Use only A to Z, 0 to 9, - and _, with no spaces. The code cannot change later.";
  if (code && !/^[A-Z0-9]/.test(code)) return "Start with a letter or a digit.";
  // Too long is said at once and nothing is cut: a code cannot change after it is added.
  if (code.length > 20)
    return `Use 2 to 20 characters; this has ${code.length}. Nothing was cut, so shorten it yourself.`;
  if (!submitted) return null;
  if (code.length < 2 || code.length > 20)
    return code
      ? `Use 2 to 20 characters; this has ${code.length}.`
      : "Enter a code of 2 to 20 characters, such as CEMENT.";
  return null;
}

/** Why a pack quantity cannot be used, or null: a number above 0 with up to 3 decimals, never rounded. */
export function packQuantityProblem(
  raw: string,
  decimals?: number | null,
): string | null {
  const s = raw.trim();
  if (!/^[0-9]{1,12}(\.[0-9]{1,3})?$/.test(s) || Number(s) <= 0)
    return "Enter a quantity above 0 with up to 3 decimals, like 50 or 0.5.";
  // UM-02: the unit's own decimals, counted after trailing zeros are dropped (50.500 has 1).
  if (decimals !== null && decimals !== undefined) {
    const used = (s.split(".")[1] ?? "").replace(/0+$/, "").length;
    if (used > decimals)
      return decimals === 0
        ? "This unit takes whole numbers only, like 500."
        : `This unit takes up to ${decimals} decimals.`;
  }
  return null;
}

// ---- PM-01: Product Master ----

/** One group-wide product. Name, kind, HSN, GST rate and unit lock once any company item is linked. */
export type Product = {
  id: string;
  code: string;
  name: string;
  kind: "goods" | "service";
  hsn: string;
  gstRate: string;
  unit: string;
  productGroup: MasterRef | null;
  productSubGroup: MasterRef | null;
  category: MasterRef | null;
  manufacturer: MasterRef | null;
  packingSize: MasterRef | null;
  active: boolean;
  version: number;
  createdAt: string;
  updatedAt: string | null;
  /** Items linked to it in every company of the group. */
  linkedItems: number;
  locked: boolean;
  /** PM-06: only an approved product can be linked to an item. */
  approval: "pending" | "approved" | "rejected";
  submittedBy: string | null;
  submittedByYou: boolean;
  approvedBy: string | null;
  approvedAt: string | null;
  rejectionReason: string | null;
  /** DUET-FIX 14: Stop Billing holds new bills of this product in every company of the group. */
  stopBilling?: boolean;
  stopBillingReason?: string | null;
};

export type ProductsResponse = {
  products: Product[];
  total: number;
  page: number;
  pageSize: number;
  can: MasterRights;
  canLink: boolean;
  canApprove: boolean;
};

export type ProductChoices = {
  productGroups: MasterRef[];
  subGroups: (MasterRef & { parentId?: string })[];
  categories: MasterRef[];
  manufacturers: MasterRef[];
  packingSizes: (MasterRef & { unit: string })[];
  units: { code: string; name: string }[];
  gstRates: string[];
};

/** A company item not yet linked, with the group's products it could be linked to. */
export type LinkReviewItem = {
  id: string;
  code: string;
  name: string;
  kind: string;
  hsn: string;
  gstRate: string;
  unit: string;
  candidates: { id: string; code: string; name: string; sameName: boolean }[];
};

export const PRODUCT_ACTION: Record<string, string> = {
  "master.product_created": "Added",
  "master.product_updated": "Changed",
  "master.product_deactivated": "Made inactive",
  "master.product_reactivated": "Made active again",
  "master.product_item_linked": "Item linked",
  "master.product_item_unlinked": "Item unlinked",
  "master.product_item_created": "Item made from it",
  "master.product_unit_added": "Unit added",
  "master.product_unit_changed": "Unit changed",
  "master.product_code_added": "Code added",
  "master.product_code_changed": "Code changed",
  "master.product_attributes_changed": "Attributes changed",
  "master.product_approved": "Approved",
  "master.product_rejected": "Rejected",
  "master.product_submitted": "Sent for approval again",
};

/** PM-05: a product attribute of the group (grade, variety, quality) with its allowed values. */
export type ProductAttributeDef = {
  id: string;
  code: string;
  name: string;
  category: MasterRef | null;
  active: boolean;
  version: number;
  values: { id: string; value: string; active: boolean }[];
  createdAt: string;
  updatedAt: string | null;
};
export type ProductAttributeChoice = {
  attribute: ProductAttributeDef;
  valueId: string | null;
  value: string | null;
};

/** PM-04: kinds of other code of a product, with their words. */
export const PRODUCT_CODE_TYPE: Record<string, string> = {
  barcode: "Barcode",
  supplier: "Supplier code",
  oil_company: "Oil company code",
  mfms: "MFMS code",
  other: "Other code",
};

/** PM-04: one other code of a product. unit null means the product's own unit. */
export type ProductCode = {
  id: string;
  type: string;
  code: string;
  unit: string | null;
  source: string | null;
  active: boolean;
  version: number;
  createdAt: string;
  updatedAt: string | null;
};
export type ProductCodesResponse = {
  unit: string;
  units: string[];
  types: string[];
  codes: ProductCode[];
};

/** PM-03: one other unit of a product: 1 unit = quantity of the product's own unit. */
export type ProductUnit = {
  id: string;
  unit: string;
  unitName: string;
  quantity: string;
  active: boolean;
  version: number;
  createdAt: string;
  updatedAt: string | null;
};
export type ProductUnitsResponse = {
  unit: string;
  locked: boolean;
  units: ProductUnit[];
};

/** The words for one history entry of a product. */
export function productChanges(
  action: string,
  details: Record<string, unknown>,
): string[] {
  const item = details.item as { code?: unknown } | undefined;
  if (
    action === "master.product_item_linked" ||
    action === "master.product_item_unlinked" ||
    action === "master.product_item_created"
  ) {
    const parts = [String(item?.code ?? "")];
    const n = details.itemName as { from?: unknown; to?: unknown } | undefined;
    if (n && typeof n === "object")
      parts.push(
        `renamed from ${String(n.from ?? "")} to ${String(n.to ?? "")}`,
      );
    return parts;
  }
  if (action === "master.product_attributes_changed") {
    const changes = (details.attributes ?? {}) as Record<
      string,
      { from?: unknown; to?: unknown }
    >;
    return Object.entries(changes)
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([code, c]) =>
        String(c?.to ?? "") ? `${code} ${String(c.to)}` : `${code} cleared`,
      );
  }
  if (
    action === "master.product_code_added" ||
    action === "master.product_code_changed"
  ) {
    const parts = [
      `${PRODUCT_CODE_TYPE[String(details.codeType)] ?? String(details.codeType ?? "")} ${String(details.otherCode ?? "")}`,
    ];
    const u = details.unit;
    if (typeof u === "string") parts.push(`unit ${u}`);
    else if (u && typeof u === "object")
      parts.push(
        `unit ${String((u as { from?: unknown }).from ?? "")} to ${String((u as { to?: unknown }).to ?? "")}`,
      );
    const src = details.source as { from?: unknown; to?: unknown } | undefined;
    if (src && typeof src === "object")
      parts.push(`source changed to ${String(src.to ?? "") || "none"}`);
    if (typeof details.active === "boolean")
      parts.push(details.active ? "made active" : "made inactive");
    return parts;
  }
  if (action === "master.product_unit_added") {
    return [
      `1 ${String(details.unit ?? "")} = ${String(details.quantity ?? "")} ${String(details.productUnit ?? "")}`,
    ];
  }
  if (action === "master.product_unit_changed") {
    const parts = [String(details.unit ?? "")];
    const q = details.quantity as { from?: unknown; to?: unknown } | undefined;
    if (q && typeof q === "object")
      parts.push(`quantity ${String(q.from ?? "")} to ${String(q.to ?? "")}`);
    if (typeof details.active === "boolean")
      parts.push(details.active ? "made active" : "made inactive");
    return parts;
  }
  if (action === "master.product_created")
    return [`added as ${String(details.name ?? "")}`];
  if (action === "master.product_rejected")
    return [String(details.reason ?? "")];
  if (
    action === "master.product_approved" ||
    action === "master.product_submitted"
  )
    return [];
  const parts: string[] = [];
  for (const [key, label] of [
    ["name", "name"],
    ["kind", "kind"],
    ["hsn", "HSN"],
    ["gstRate", "GST"],
    ["unit", "unit"],
  ] as const) {
    const p = details[key] as { from?: unknown; to?: unknown } | undefined;
    if (p && typeof p === "object")
      parts.push(
        `${label} changed from ${String(p.from ?? "")} to ${String(p.to ?? "")}`,
      );
  }
  for (const [key, label] of [
    ["productGroup", "product group"],
    ["productSubGroup", "sub-group"],
    ["category", "category"],
    ["manufacturer", "manufacturer"],
    ["packingSize", "packing size"],
  ] as const) {
    if (details[key]) parts.push(`${label} changed`);
  }
  return parts;
}

/** PARTY-01: one GST registration of a party. */
export type PartyGSTIN = {
  id: string;
  gstin: string;
  stateCode: string;
  validFrom: string;
  cancelledFrom: string | null;
  active: boolean;
};

/** PARTY-01: one party of the group: one verified identity, one per PAN. */
export type Party = {
  id: string;
  code: string;
  legalName: string;
  tradeName: string | null;
  pan: string | null;
  gstins: PartyGSTIN[];
  active: boolean;
  version: number;
  approval: "pending" | "approved" | "rejected";
  submittedBy: string | null;
  submittedByYou: boolean;
  approvedBy: string | null;
  approvedAt: string | null;
  rejectionReason: string | null;
  createdAt: string;
  updatedAt: string | null;
};

/** PARTY-02: a company account offered for a party through its GSTIN. "gstin": the GSTIN is one of the party's registrations; "pan": it only carries the party's PAN. */
export type AccountCandidate = {
  id: string;
  code: string;
  name: string;
  match: "gstin" | "pan";
};
export type ReviewAccount = {
  id: string;
  code: string;
  name: string;
  gstin: string;
  candidate: AccountCandidate | null;
};
export type AccountReviewResponse = {
  accounts: ReviewAccount[];
  total: number;
  canLink: boolean;
  canConfirmPAN: boolean;
};

/** PARTY-02: one customer or supplier account linked to a party, in any company of the group. */
export type PartyAccount = {
  companyId: string;
  companyCode: string;
  companyName: string;
  role: "customer" | "supplier";
  id: string;
  code: string;
  name: string;
  gstin: string | null;
  active: boolean;
};
export type PartyAccountsResponse = {
  accounts: PartyAccount[];
  customer: boolean;
  supplier: boolean;
};

/** PARTY-03: one linked account's posted balance in its company (debit minus credit). Never netted across companies. */
export type PartyBalance = {
  companyId: string;
  companyCode: string;
  companyName: string;
  role: "customer" | "supplier";
  id: string;
  code: string;
  name: string;
  balance: string;
};
export type PartyBalancesResponse = {
  balances: PartyBalance[];
  hiddenCompanies: number;
};

/** How a party balance reads: a customer's debit is receivable, a supplier's credit is payable. */
export function balanceWords(
  role: "customer" | "supplier",
  balance: string,
): string {
  const n = Number(balance);
  if (n === 0) return "Nothing due";
  const amount = Math.abs(n).toLocaleString("en-IN", {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
  if (role === "customer")
    return n > 0
      ? `₹${amount} receivable`
      : `₹${amount} advance from the customer`;
  return n < 0 ? `₹${amount} payable` : `₹${amount} advance to the supplier`;
}

/** PARTY-04: one party ledger across the group; each line led by its company code, each company with its own balance. */
export type PartyLedgerAccount = {
  companyCode: string;
  companyName: string;
  role: "customer" | "supplier";
  code: string;
  name: string;
  opening: string;
  debit: string;
  credit: string;
  closing: string;
};
export type PartyLedgerLine = {
  date: string;
  companyCode: string;
  role: "customer" | "supplier";
  account: string;
  number: string;
  source: string;
  type?: string;
  narration: string;
  debit: string;
  credit: string;
  balance: string;
};
/** One side's totals for one company, or across the companies shown when companyCode is absent (DUET-FIX 05). */
export type PartyLedgerTotal = {
  companyCode?: string;
  companyName?: string;
  role: "customer" | "supplier";
  accounts: number;
  opening: string;
  debit: string;
  credit: string;
  closing: string;
};
export type PartyLedgerResponse = {
  from: string;
  to: string;
  accounts: PartyLedgerAccount[];
  lines: PartyLedgerLine[];
  truncated: boolean;
  hiddenCompanies: number;
  companyTotals?: PartyLedgerTotal[];
  groupTotals?: PartyLedgerTotal[];
};

export type PartiesResponse = {
  parties: Party[];
  total: number;
  page: number;
  pageSize: number;
  can: MasterRights;
  canApprove: boolean;
};

export const PARTY_ACTION: Record<string, string> = {
  "master.party_created": "Added",
  "master.party_updated": "Changed",
  "master.party_gstin_added": "Registration added",
  "master.party_gstin_changed": "Registration changed",
  "master.party_approved": "Approved",
  "master.party_rejected": "Rejected",
  "master.party_submitted": "Sent for approval again",
  "master.party_customer_linked": "Customer linked",
  "master.party_customer_unlinked": "Customer unlinked",
  "master.party_supplier_linked": "Supplier linked",
  "master.party_supplier_unlinked": "Supplier unlinked",
};

/** The words for one history entry of a party. */
export function partyChanges(
  action: string,
  d: Record<string, unknown>,
): string[] {
  const pair = (k: string, label: string) => {
    const v = d[k] as { from?: unknown; to?: unknown } | undefined;
    return v && typeof v === "object"
      ? [
          `${label} ${String(v.from ?? "") || "blank"} to ${String(v.to ?? "") || "blank"}`,
        ]
      : [];
  };
  switch (action) {
    case "master.party_created":
      return [
        `added as ${String(d.legalName ?? "")}`,
        ...(d.pan ? [`PAN ${String(d.pan)}`] : []),
      ];
    case "master.party_gstin_added":
      return [`${String(d.gstin ?? "")} from ${String(d.validFrom ?? "")}`];
    case "master.party_gstin_changed":
      return [
        String(d.gstin ?? ""),
        ...(d.cancelledFrom
          ? [`cancelled from ${String(d.cancelledFrom)}`]
          : []),
        ...(typeof d.active === "boolean"
          ? [d.active ? "made active" : "made inactive"]
          : []),
      ];
    case "master.party_rejected":
      return [String(d.reason ?? "")];
    case "master.party_updated":
      return [
        ...pair("legalName", "legal name"),
        ...pair("tradeName", "trade name"),
        ...pair("pan", "PAN"),
        ...(typeof d.active === "boolean"
          ? [d.active ? "made active" : "made inactive"]
          : []),
      ];
    default:
      return [];
  }
}

const GSTIN_CHARS = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ";

/** The GSTIN check character of the first 14 characters (the same method the server uses). */
export function gstinCheck(first14: string): string {
  let sum = 0;
  for (let i = 0; i < 14; i++) {
    const p = GSTIN_CHARS.indexOf(first14[i]) * (1 + (i % 2));
    sum += Math.floor(p / 36) + (p % 36);
  }
  return GSTIN_CHARS[(36 - (sum % 36)) % 36];
}

/** A hint while typing a GSTIN, or null when it looks right. The server checks again. */
export function gstinHint(g: string): string | null {
  if (!/^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$/.test(g))
    return "15 characters: state code, PAN, entity number, Z and a check character.";
  if (gstinCheck(g.slice(0, 14)) !== g[14])
    return "The last character does not match the rest. Check for a typing mistake.";
  return null;
}
