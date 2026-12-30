/**
 * The group's shared reference catalogues (Duet D2.2, migration 00091): geography, payment modes,
 * adjustment reasons, bank directory, brands, HSN/SAC, TDS/TCS and departments/designations. The
 * rules come from the server (GET /masters/ref) so the screens and the server never disagree.
 */
export type RefRights = { view: boolean; create: boolean; edit: boolean; delete: boolean; download: boolean };

export type RefCatalogue = {
  key: string;
  catalogue: string;
  resource: string;
  section: string;
  title: string;
  noun: string;
  description: string;
  parent?: string;
  parentRequired: boolean;
  codeHint: string;
  refLabel?: string;
  refHint?: string;
  refRequired: boolean;
};

export type RefCatalogueRow = RefCatalogue & { can: RefRights; count: number };

export type RefParent = { id: string; code: string; name: string; active: boolean };

export type RefEntry = {
  id: string;
  code: string;
  name: string;
  ref: string | null;
  aliases: string[];
  parent: RefParent | null;
  active: boolean;
  deleted: boolean;
  children: number;
  version: number;
  createdAt: string;
  createdBy: string | null;
  updatedAt: string | null;
  updatedBy: string | null;
  available: boolean;
  blockedReason?: string;
  /** GEO-01: geography fields, null on other lists and on entries not yet given them. */
  stateKind?: string | null;
  capital?: string | null;
  capitalRole?: string | null;
  additionalCapital?: string | null;
  additionalCapitalRole?: string | null;
  shortCode?: string | null;
  lgdCode?: string | null;
  source?: string | null;
  confidence?: string | null;
  linkBasis?: string | null;
};

export type RefStatus = "active" | "inactive" | "deleted" | "all";

export type RefListResponse = { catalogue: RefCatalogue; entries: RefEntry[]; total: number; page: number; pageSize: number; can: RefRights };

export const REF_ACTION: Record<string, string> = {
  "master.reference_created": "Added",
  "master.reference_updated": "Changed",
  "master.reference_disabled": "Made inactive",
  "master.reference_reactivated": "Made active again",
  "master.reference_recycled": "Moved to the recycle bin",
  "master.reference_restored": "Restored from the recycle bin",
  "master.reference_exported": "Downloaded",
};

/** The screens of the reference catalogues, for the menu and the master rights list. */
export const REF_RESOURCES = ["master.geography", "master.reference", "master.brand", "master.tax_reference", "master.people"] as const;

/** Upper case, no spaces, as the server stores a code; leading zeros stay. */
export function refCode(raw: string) {
  return raw.trim().toUpperCase();
}

/** IST date and time as DD/MM/YYYY HH:mm:ss, or empty. */
export function istDateTime(iso: string | null | undefined) {
  if (!iso) return "";
  const d = new Date(new Date(iso).getTime() + 330 * 60_000);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${p(d.getUTCDate())}/${p(d.getUTCMonth() + 1)}/${d.getUTCFullYear()} ${p(d.getUTCHours())}:${p(d.getUTCMinutes())}:${p(d.getUTCSeconds())}`;
}

