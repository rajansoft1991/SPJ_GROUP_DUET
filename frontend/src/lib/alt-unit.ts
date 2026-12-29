/** Exact quantity conversion between an item unit and its alternate unit. Never rounds. */

const POW = (n: number) => BigInt(10) ** BigInt(n);

function toScaled(x: string): { v: bigint; s: number } | null {
  const m = /^(\d+)(?:\.(\d+))?$/.exec(x.trim());
  if (!m) return null;
  const f = m[2] ?? "";
  return { v: BigInt(m[1] + f), s: f.length };
}

function formatQty(milli: bigint): string {
  const k = BigInt(1000);
  const frac = (milli % k).toString().padStart(3, "0").replace(/0+$/, "");
  return (milli / k).toString() + (frac ? "." + frac : "");
}

/** Base quantity of `altQty` alternate units, when 1 alternate unit = `factor` item units. */
export function baseFromAlt(altQty: string, factor: string): string | null {
  const a = toScaled(altQty), b = toScaled(factor);
  if (!a || !b || a.v === BigInt(0) || b.v === BigInt(0)) return null;
  const prod = a.v * b.v, scale = a.s + b.s;
  let milli: bigint;
  if (scale <= 3) milli = prod * POW(3 - scale);
  else {
    const d = POW(scale - 3);
    if (prod % d !== BigInt(0)) return null;
    milli = prod / d;
  }
  return formatQty(milli);
}

/** Alternate quantity of `qty` item units, when 1 alternate unit = `factor` item units. */
export function altFromBase(qty: string, factor: string): string | null {
  const a = toScaled(qty), b = toScaled(factor);
  if (!a || !b || a.v === BigInt(0) || b.v === BigInt(0)) return null;
  // qty / factor, kept exact at 3 decimals.
  const num = a.v * POW(b.s + 3);
  const den = b.v * POW(a.s);
  if (num % den !== BigInt(0)) return null;
  return formatQty(num / den);
}
