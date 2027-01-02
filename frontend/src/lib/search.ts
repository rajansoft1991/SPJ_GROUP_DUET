/** Digit queries search digit fields. Letter queries search letter fields. Mixed queries search both. */
export function matchesSearch(query: string, fields: { code?: string; name?: string; digits?: string; letters?: string }) {
  const q = query.trim();
  if (!q) return true;
  const code = fields.code ?? "";
  const name = fields.name ?? "";
  const digits = fields.digits ?? "";
  const letters = fields.letters ?? "";
  if (/^[0-9]+$/.test(q)) return `${code}${digits}`.replace(/\D/g, "").includes(q);
  if (!/[0-9]/.test(q)) {
    const needle = q.toLowerCase();
    return name.toLowerCase().includes(needle) || letters.toLowerCase().includes(needle) || code.replace(/[0-9]/g, "").toLowerCase().includes(needle);
  }
  const needle = q.toLowerCase();
  return [code, name, digits, letters].some((part) => part.toLowerCase().includes(needle));
}
