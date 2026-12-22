import { makeRequestIdentity } from "@/lib/request-identity";

/** Session identity for one CSV import. The file text is hashed and is not stored. */

export type ImportScope = {
  actorId: string;
  companyId: string;
  module: string;
  path: string;
};

export async function importContentHash(csv: string): Promise<string> {
  const bytes = new TextEncoder().encode(csv);
  const digest = await crypto.subtle.digest("SHA-256", bytes);
  return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

export function importIntentSlot(scope: ImportScope, hash: string): string {
  return `import:${scope.actorId}:${scope.companyId}:${scope.module}:${scope.path}:${hash}`;
}

/** Reuses the key of an unfinished import of this exact file. A finished import starts a new key. */
export function takeImportKey(slot: string): string {
  const saved = sessionStorage.getItem(slot);
  if (saved) return saved;
  const made = makeRequestIdentity();
  sessionStorage.setItem(slot, made);
  return made;
}

export function releaseImportKey(slot: string) {
  sessionStorage.removeItem(slot);
}
