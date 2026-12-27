"use client";

import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Boxes, PackageOpen } from "lucide-react";
import { toast } from "sonner";
import { api, errorMessage } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { EmptyState, FormDialog, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { PageHeader } from "@/components/shell/page-header";
import { useCompany } from "@/components/shell/context";
import { fieldErrors } from "@/components/admin/shared";

/*
 * Duet D2.4 and D2.5 on Cursor's verified stock contracts (docs/PRODUCT_STOCK_API.md):
 *   - StockPicker lists what a branch can send out on a date (GET /inventory/product-stock, purpose
 *     sale or transfer), with packed and loose quantity and whether the item may go below zero. It
 *     never decides stock: posting does.
 *   - LineChooser names the approved manufacturer and pack of the item (required where the product
 *     says so) and gives the exact quantity in the item's unit, from packs or another unit.
 *   - PackOpeningView confirms classify or break through POST /inventory/pack-conversions with one
 *     request identity, and lists the conversions made.
 */

export type StockRow = {
  itemId: string; itemCode: string; itemName: string; unit: string; productId: string | null; productCode: string | null;
  manufacturerId: string | null; linked: boolean; quantity: string; negativeOpen: boolean; packedPacks: string; looseQty: string; allowLooseSale: boolean;
};
type StockResponse = { branchId: string; asOf: string; purpose: string; rows: StockRow[] };

export type Picked = { row: StockRow; quantity: string; note: string; manufacturerId: string | null; packId: string | null };

function useStock(branchId: string, purpose: "sale" | "transfer" | "inward", asOf: string | undefined, enabled = true) {
  const { companyId } = useCompany();
  const q = new URLSearchParams({ branch: branchId, purpose });
  if (asOf) q.set("asOf", asOf);
  return useQuery({
    queryKey: ["product-stock", companyId, branchId, purpose, asOf],
    queryFn: ({ signal }) => api<StockResponse>(`/c/${companyId}/inventory/product-stock?${q}`, { signal }),
    enabled: enabled && !!branchId,
  });
}

/** Multiplies a decimal quantity by a whole number of packs, exactly, at 3 decimals. */
export function packQuantity(packSize: string, packs: string): string | null {
  if (!/^\d+$/.test(packs) || !/^\d+(\.\d{1,3})?$/.test(packSize) || Number(packs) <= 0) return null;
  return convertQuantity(packs, packSize);
}

const POW = (n: number) => BigInt(10) ** BigInt(n);
function toScaled(x: string): { v: bigint; s: number } | null {
  const m = /^(\d+)(?:\.(\d+))?$/.exec(x);
  if (!m) return null;
  const f = m[2] ?? "";
  return { v: BigInt(m[1] + f), s: f.length };
}

/**
 * The quantity in the item's unit of `qty` typed in a unit worth `factor` item units, exactly.
 * Null when the result does not fit 3 decimals (COMMON-04: an entry that is not exact is refused,
 * never rounded). 500 g with the gram's factor 0.001 is 0.5 kg.
 */
export function convertQuantity(qty: string, factor: string): string | null {
  const a = toScaled(qty), b = toScaled(factor);
  if (!a || !b || a.v === BigInt(0) || b.v === BigInt(0)) return null;
  const prod = a.v * b.v, scale = a.s + b.s;
  // Bring to 3 decimals; anything beyond must be zero.
  let milli: bigint;
  if (scale <= 3) milli = prod * POW(3 - scale);
  else {
    const d = POW(scale - 3);
    if (prod % d !== BigInt(0)) return null;
    milli = prod / d;
  }
  const k = BigInt(1000);
  const frac = (milli % k).toString().padStart(3, "0").replace(/0+$/, "");
  return (milli / k).toString() + (frac ? "." + frac : "");
}

export type PickOptions = {
  itemId: string; unit: string; productId: string | null; manufacturerRequired: boolean;
  manufacturers: { id: string; code: string; name: string; packs: { id: string; code: string; name: string; quantity: string; unit: string; itemQuantity: string | null }[] }[];
  units: { code: string; name: string; factor: string; source: string }[];
};
export type LineChoice = { quantity: string; note: string; manufacturerId: string | null; packId: string | null };

/** The branch's stock by manufacturer and pack, apart from the catalogue's approvals (GET /pick-stock). */
export type PickStock = {
  branchId: string; asOf: string;
  manufacturers: { id: string; code: string; name: string }[];
  approvals: { itemId: string; manufacturerId: string; packIds: string[] }[];
  balances: { itemId: string; manufacturerId: string | null; packId: string | null; quantity: string }[];
};
/** One item's stock: by manufacturer, by manufacturer and pack ("maker/pack", "maker/" for loose), and not named. */
export type ItemStock = { byMaker: Record<string, number>; byPair: Record<string, number>; unnamed: number };
export const NO_STOCK: ItemStock = { byMaker: {}, byPair: {}, unnamed: 0 };

export function itemStock(s: PickStock | undefined, itemId: string): ItemStock {
  const out: ItemStock = { byMaker: {}, byPair: {}, unnamed: 0 };
  for (const b of s?.balances ?? []) {
    if (b.itemId !== itemId) continue;
    const q = Number(b.quantity);
    if (!b.manufacturerId) { out.unnamed += q; continue; }
    out.byMaker[b.manufacturerId] = (out.byMaker[b.manufacturerId] ?? 0) + q;
    const k = `${b.manufacturerId}/${b.packId ?? ""}`;
    out.byPair[k] = (out.byPair[k] ?? 0) + q;
  }
  return out;
}

type Purpose = "sale" | "transfer" | "inward";
type MakerChoice = { id: string; name: string; available: number | null; fromUnnamed: boolean };

/**
 * The manufacturers a line may use. Inward: every approved one. Outward: the approved ones that
 * have stock at the branch (catalogue approval is not stock); every approved one where the item
 * may go below zero; and, where the only stock is older stock that names no manufacturer, every
 * approved one, so the user names it.
 */
export function validMakers(o: PickOptions, stock: ItemStock, purpose: Purpose, negativeOpen: boolean): MakerChoice[] {
  const approved = o.manufacturers.map((m) => ({ id: m.id, name: m.name, available: purpose === "inward" ? null : (stock.byMaker[m.id] ?? 0), fromUnnamed: false }));
  if (purpose === "inward" || (purpose === "sale" && negativeOpen)) return approved;
  const named = approved.filter((m) => (m.available ?? 0) > 0);
  if (named.length > 0) return named;
  if (stock.unnamed > 0) return approved.map((m) => ({ ...m, fromUnnamed: true }));
  return [];
}

/** The packs of one manufacturer a line may use: outward, those with stock, unless the stock is not named or may go below zero. */
export function validPacks(o: PickOptions, stock: ItemStock, purpose: Purpose, negativeOpen: boolean, maker: MakerChoice | undefined) {
  const m = o.manufacturers.find((x) => x.id === maker?.id);
  if (!m || !maker) return [];
  const all = m.packs.filter((p) => p.itemQuantity).map((p) => ({ ...p, available: purpose === "inward" ? null : (stock.byPair[`${m.id}/${p.id}`] ?? 0) }));
  if (purpose === "inward" || maker.fromUnnamed || (purpose === "sale" && negativeOpen)) return all;
  return all.filter((p) => (p.available ?? 0) > 0);
}

// undefined: not chosen yet, so a single valid option is taken; "": chosen as none (loose, or not named).
type ChooserState = { maker?: string; pack?: string; packs: string; qty: string; unit: string };

/** The line a chooser state makes, or why it makes none. */
export function chooseLine(o: PickOptions, st: { maker: string; pack: string; packs: string; qty: string; unit: string }): [LineChoice | null, string | null] {
  const chosen = o.manufacturers.find((m) => m.id === st.maker);
  const p = chosen?.packs.find((x) => x.id === st.pack);
  const u = o.units.find((x) => x.code === (st.unit || o.unit));
  if (o.manufacturerRequired && !st.maker) return [null, "Choose the manufacturer; this product needs one."];
  let quantity: string | null;
  let note = chosen ? chosen.name : "";
  if (p) {
    if (!p.itemQuantity) return [null, `A ${p.name} does not convert exactly to ${o.unit}.`];
    quantity = packQuantity(p.itemQuantity, st.packs);
    if (!quantity) return [null, "Enter a whole number of packs."];
    note = `${note}, ${st.packs} × ${p.name}`;
  } else {
    if (!st.qty) return [null, null];
    quantity = u ? convertQuantity(st.qty, u.factor) : null;
    if (!quantity) return [null, `This quantity does not convert exactly to ${o.unit} at 3 decimals.`];
    if (u && u.code !== o.unit) note = `${note ? note + ", " : ""}${st.qty} ${u.code}`;
  }
  return [{ quantity, note, manufacturerId: st.maker || null, packId: st.pack || null }, null];
}

/**
 * Duet D2.4: the manufacturer, pack and quantity of one item (GET /pick-options/{item}), offered
 * from the branch's real stock by manufacturer and pack (outward) or from the approvals (inward).
 * One valid manufacturer or pack is taken at once; several are offered to choose from. A quantity
 * is typed as a number of packs or in any unit that converts exactly to the item's unit.
 */
export function LineChooser({ itemId, purpose = "sale", negativeOpen = false, stock = NO_STOCK, presetMaker, onChange }: {
  itemId: string; purpose?: Purpose; negativeOpen?: boolean; stock?: ItemStock; presetMaker?: string;
  onChange: (c: LineChoice | null) => void;
}) {
  const { companyId } = useCompany();
  const opts = useQuery({
    queryKey: ["pick-options", companyId, itemId],
    queryFn: ({ signal }) => api<PickOptions>(`/c/${companyId}/pick-options/${itemId}`, { signal }),
  });
  const [st, setSt] = useState<ChooserState>({ packs: "1", qty: "", unit: "" });
  const o = opts.data;
  const makers = o ? validMakers(o, stock, purpose, negativeOpen) : [];
  const single = makers.length === 1 && (o?.manufacturerRequired || purpose === "inward" || stock.unnamed <= 0) ? makers[0].id : "";
  const preset = presetMaker && makers.some((m) => m.id === presetMaker) ? presetMaker : "";
  const maker = st.maker ?? (preset || single);
  const makerChoice = makers.find((m) => m.id === maker);
  const packs = o ? validPacks(o, stock, purpose, negativeOpen, makerChoice) : [];
  const looseStock = purpose === "inward" || !makerChoice || makerChoice.fromUnnamed || (stock.byPair[`${maker}/`] ?? 0) > 0 || (purpose === "sale" && negativeOpen);
  const pack = st.pack ?? (packs.length === 1 && !looseStock ? packs[0].id : "");
  const eff = { maker, pack, packs: st.packs, qty: st.qty, unit: st.unit };
  let [choice, problem] = o ? chooseLine(o, eff) : [null, null];
  if (o && purpose !== "inward" && o.manufacturers.length > 0 && makers.length === 0) {
    [choice, problem] = [null, "No approved manufacturer of this item has stock at the branch."];
  }
  // Answer the parent whenever the line changes, also when a single option is taken by itself.
  const key = JSON.stringify(choice);
  useEffect(() => {
    onChange(JSON.parse(key) as LineChoice | null);
  }, [key, onChange]);
  const update = (patch: Partial<ChooserState>) => setSt({ ...st, ...patch });
  const kg = (n: number | null) => (n === null ? "" : ` (${n} ${o?.unit ?? ""}${purpose === "sale" && n <= 0 ? ", below zero" : ""})`);
  if (opts.isError) return <Alert tone="error">{errorMessage(opts.error)}</Alert>;
  if (!o) return null;
  const chosen = o.manufacturers.find((m) => m.id === maker);
  const p = chosen?.packs.find((x) => x.id === pack);
  return (
    <div className="grid gap-2 sm:grid-cols-3" data-testid="line-chooser">
      {o.manufacturers.length > 0 && (
        <Field label={o.manufacturerRequired ? "Manufacturer (required)" : "Manufacturer"} htmlFor="lc-maker">
          <Select id="lc-maker" value={maker} onChange={(e) => update({ maker: e.target.value, pack: undefined })}>
            <option value="">{o.manufacturerRequired ? "Choose" : "Not named"}</option>
            {makers.map((m) => <option key={m.id} value={m.id}>{m.name}{m.fromUnnamed ? ` (stock not yet named: ${stock.unnamed} ${o.unit})` : kg(m.available)}</option>)}
          </Select>
        </Field>
      )}
      {o.manufacturerRequired && o.manufacturers.length === 0 && (
        <Alert tone="error" className="sm:col-span-3">This product needs a manufacturer, but none is approved for it yet.</Alert>
      )}
      {chosen && packs.length > 0 && (
        <Field label="Pack" htmlFor="lc-pack">
          <Select id="lc-pack" value={pack} onChange={(e) => update({ pack: e.target.value })}>
            {looseStock && <option value="">Loose, by quantity</option>}
            {!looseStock && !pack && <option value="">Choose</option>}
            {packs.map((x) => <option key={x.id} value={x.id}>{x.name} ({x.quantity} {x.unit}{x.itemQuantity && x.unit !== o.unit ? ` = ${x.itemQuantity} ${o.unit}` : ""}){x.available !== null ? `, ${x.available} ${o.unit} in stock` : ""}</option>)}
          </Select>
        </Field>
      )}
      {p ? (
        <Field label="Packs" htmlFor="lc-packs"><Input id="lc-packs" inputMode="numeric" value={st.packs} onChange={(e) => update({ packs: e.target.value })} /></Field>
      ) : (
        <>
          <Field label="Quantity" htmlFor="lc-qty"><Input id="lc-qty" inputMode="decimal" value={st.qty} onChange={(e) => update({ qty: e.target.value })} /></Field>
          <Field label="In unit" htmlFor="lc-unit">
            <Select id="lc-unit" value={st.unit || o.unit} onChange={(e) => update({ unit: e.target.value })}>
              {o.units.map((x) => <option key={x.code} value={x.code}>{x.code}{x.code !== o.unit ? ` (1 = ${x.factor} ${o.unit})` : ""}</option>)}
            </Select>
          </Field>
        </>
      )}
      <p className="text-sm text-muted-foreground sm:col-span-3" data-testid="line-result">
        {problem ?? (choice ? `Line quantity: ${choice.quantity} ${o.unit}` : "")}
      </p>
    </div>
  );
}

/**
 * Duet D2.5: the manufacturer and pack of one voucher line, for a line that bills an older
 * delivery challan line saved without them. Only the product's approved manufacturers and packs
 * are offered. A challan line that has them keeps them: the choice is then shown, not offered.
 */
export function MakerSelect({ itemId, maker, pack, locked, label, onChange }: {
  itemId: string; maker: string | null; pack: string | null; locked: boolean; label: string;
  onChange: (maker: string | null, pack: string | null) => void;
}) {
  const { companyId } = useCompany();
  const opts = useQuery({
    queryKey: ["pick-options", companyId, itemId],
    queryFn: ({ signal }) => api<PickOptions>(`/c/${companyId}/pick-options/${itemId}`, { signal }),
  });
  const o = opts.data;
  if (!o || !o.manufacturers || (o.manufacturers.length === 0 && !o.manufacturerRequired)) return null;
  const chosen = o.manufacturers.find((m) => m.id === maker);
  if (locked) {
    const p = chosen?.packs.find((x) => x.id === pack);
    return <p className="mt-1 text-[0.75rem] text-muted-foreground" data-testid="maker-locked">From the challan: {chosen?.name ?? "manufacturer"}{p ? `, ${p.name}` : ""}</p>;
  }
  return (
    <div className="mt-1 grid grid-cols-2 gap-1" data-testid="maker-select">
      <Select aria-label={`${label} manufacturer`} value={maker ?? ""} onChange={(e) => onChange(e.target.value || null, null)}>
        <option value="">{o.manufacturerRequired ? "Choose manufacturer (required)" : "No manufacturer"}</option>
        {o.manufacturers.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
      </Select>
      <Select aria-label={`${label} pack`} value={pack ?? ""} disabled={!chosen || chosen.packs.length === 0} onChange={(e) => onChange(maker, e.target.value || null)}>
        <option value="">No pack</option>
        {(chosen?.packs ?? []).map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
      </Select>
    </div>
  );
}

/**
 * A dialog that picks one item of a branch, with its manufacturer, pack and exact quantity. It can
 * start from the item (item first) or from a manufacturer (manufacturer first): outward, a
 * manufacturer lists only the items it has stock of at the branch; inward, the items approved for it.
 */
export function StockPicker({ branchId, asOf, purpose, onPick, onClose }: { branchId: string; asOf?: string; purpose: Purpose; onPick: (p: Picked) => void; onClose: () => void }) {
  const { companyId } = useCompany();
  const stock = useStock(branchId, purpose, asOf);
  const makerStock = useQuery({
    queryKey: ["pick-stock", companyId, branchId, asOf],
    queryFn: ({ signal }) => api<PickStock>(`/c/${companyId}/pick-stock?${new URLSearchParams({ branch: branchId, ...(asOf ? { asOf } : {}) })}`, { signal }),
    enabled: !!branchId,
  });
  const [search, setSearch] = useState("");
  const [makerFilter, setMakerFilter] = useState("");
  const [row, setRow] = useState<StockRow | null>(null);
  const [choice, setChoice] = useState<LineChoice | null>(null);
  const ms = makerStock.data;
  const approved = (itemId: string, maker: string) => !!ms?.approvals.some((a) => a.itemId === itemId && a.manufacturerId === maker);
  const offersMaker = (r: StockRow, maker: string) => {
    if (!approved(r.itemId, maker)) return false;
    if (purpose === "inward" || (purpose === "sale" && r.negativeOpen)) return true;
    const st = itemStock(ms, r.itemId);
    const named = Object.values(st.byMaker).some((q) => q > 0);
    return (st.byMaker[maker] ?? 0) > 0 || (!named && st.unnamed > 0);
  };
  const rows = (stock.data?.rows ?? [])
    .filter((r) => !search || `${r.itemCode} ${r.itemName}`.toLowerCase().includes(search.toLowerCase()))
    .filter((r) => !makerFilter || offersMaker(r, makerFilter));
  const makerName = (id: string) => ms?.manufacturers.find((m) => m.id === id)?.name ?? "Manufacturer";
  const breakdown = (r: StockRow) => {
    if (purpose === "inward") return "";
    const st = itemStock(ms, r.itemId);
    const parts = Object.entries(st.byMaker).filter(([, q]) => q !== 0).map(([id, q]) => `${makerName(id)} ${q}`);
    if (st.unnamed) parts.push(`not named ${st.unnamed}`);
    return parts.join(" · ");
  };
  const title = purpose === "sale" ? "Pick from stock to sell" : purpose === "transfer" ? "Pick from stock to transfer" : "Pick an item to receive";
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={title} className="max-w-3xl"
      description={purpose === "inward"
        ? "Every item of the branch, including those with no stock."
        : `Stock of the branch${stock.data ? ` on ${stock.data.asOf.split("-").reverse().join("/")}` : ""}, by manufacturer. The voucher still checks stock when it is approved.`}
      footer={<>
        <Button variant="ghost" onClick={onClose}>Cancel</Button>
        <Button disabled={!row || !choice} onClick={() => row && choice && onPick({ row, ...choice })}>Add line</Button>
      </>}>
      <div className="space-y-3">
        {stock.isError && <Alert tone="error">{errorMessage(stock.error)}</Alert>}
        <div className="grid gap-2 sm:grid-cols-2">
          <Input aria-label="Search stock" placeholder="Search by code or name" value={search} onChange={(e) => setSearch(e.target.value)} />
          <Select aria-label="Start from a manufacturer" value={makerFilter} onChange={(e) => { setMakerFilter(e.target.value); setRow(null); setChoice(null); }}>
            <option value="">All manufacturers</option>
            {(ms?.manufacturers ?? []).map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
          </Select>
        </div>
        {stock.isSuccess && rows.length === 0 ? (
          <EmptyState icon={<Boxes />} title={purpose === "inward" ? "No item yet" : "Nothing to send out"}>
            {purpose === "inward" ? "This branch has no item to receive." : `No item of this branch has stock${makerFilter ? " of this manufacturer" : ""}${purpose === "sale" ? " or may go below zero" : ""} on this date.`}
          </EmptyState>
        ) : (
          <div className="max-h-72 overflow-y-auto">
            <Table>
              <THead><tr><TH>Item</TH><TH className="text-right">Stock</TH><TH className="text-right">Packed</TH><TH className="text-right">Loose</TH><TH /></tr></THead>
              <tbody>
                {rows.map((r) => (
                  <TR key={r.itemId} data-item={r.itemCode} className={row?.itemId === r.itemId ? "bg-muted" : ""}>
                    <TD>
                      <div className="font-medium">{r.itemName}</div>
                      <div className="text-[0.75rem] text-muted-foreground">{r.itemCode}{r.linked ? ` · ${r.productCode}` : " · not linked to a product"}</div>
                      {breakdown(r) && <div className="text-[0.75rem] text-muted-foreground" data-testid="maker-breakdown">{breakdown(r)}</div>}
                    </TD>
                    <TD className="text-right tabular-nums">{r.quantity} {r.unit}{purpose === "sale" && r.negativeOpen && <Badge tone="warning" className="ml-1">May go below zero</Badge>}</TD>
                    <TD className="text-right tabular-nums">{r.packedPacks}</TD>
                    <TD className="text-right tabular-nums">{r.looseQty}{purpose !== "inward" && !r.allowLooseSale && <Badge tone="neutral" className="ml-1">Whole packs only</Badge>}</TD>
                    <TD><Button variant="ghost" size="sm" onClick={() => { setRow(r); setChoice(null); }}>Choose</Button></TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          </div>
        )}
        {row && (
          <Card className="space-y-2 p-3">
            <div className="text-sm font-medium">{row.itemName}</div>
            <LineChooser key={`${row.itemId}/${makerFilter}`} itemId={row.itemId} purpose={purpose} negativeOpen={row.negativeOpen}
              stock={itemStock(ms, row.itemId)} presetMaker={makerFilter || undefined} onChange={setChoice} />
          </Card>
        )}
      </div>
    </FormDialog>
  );
}

// ---------- Opening packs ----------

type Conversion = { id: string; branchId: string; itemId: string; kind: "classify" | "break"; packs: string; looseQty: string; packSize: string; packUnit: string; baseUnit: string };

export function PackOpeningView() {
  const { company, companyId, branchId: working } = useCompany();
  const qc = useQueryClient();
  const [branch, setBranch] = useState(working ?? company.branches[0]?.id ?? "");
  const stock = useStock(branch, "inward", undefined, !!branch);
  const history = useQuery({ queryKey: ["pack-conversions", companyId], queryFn: ({ signal }) => api<{ conversions: Conversion[] }>(`/c/${companyId}/inventory/pack-conversions`, { signal }) });
  const [item, setItem] = useState("");
  const [kind, setKind] = useState<"break" | "classify">("break");
  const [packs, setPacks] = useState("");
  // One request identity per confirmation: a retry after a lost answer returns the saved one.
  const [key, setKey] = useState(() => crypto.randomUUID());
  const confirm = useMutation({
    mutationFn: () => api(`/c/${companyId}/inventory/pack-conversions`, { method: "POST", body: { branchId: branch, itemId: item, kind, packs }, headers: { "Idempotency-Key": key } }),
    onSuccess: () => {
      toast.success(kind === "break" ? "Packs opened into loose stock." : "Loose stock counted into packs.");
      setPacks("");
      setKey(crypto.randomUUID());
      qc.invalidateQueries({ queryKey: ["pack-conversions", companyId] });
      qc.invalidateQueries({ queryKey: ["product-stock", companyId] });
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(confirm.error);
  const linked = (stock.data?.rows ?? []).filter((r) => r.linked);
  const chosen = linked.find((r) => r.itemId === item);
  const names = new Map((stock.data?.rows ?? []).map((r) => [r.itemId, `${r.itemCode} · ${r.itemName}`]));
  const branchName = (id: string) => company.branches.find((b) => b.id === id)?.name ?? id;
  return (
    <div className="space-y-4">
      <PageHeader title="Open or count packs" description="Open whole packs into loose stock, or count loose stock back into packs. The item's total quantity and value stay the same." />
      <Card className="grid gap-3 p-4 sm:grid-cols-2">
        <Field label="Branch" htmlFor="po-branch">
          <Select id="po-branch" value={branch} onChange={(e) => { setBranch(e.target.value); setItem(""); }}>
            {company.branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
          </Select>
        </Field>
        <Field label="Item" htmlFor="po-item" error={fe.itemId}>
          <Select id="po-item" value={item} onChange={(e) => setItem(e.target.value)}>
            <option value="">Choose a product-linked item</option>
            {linked.map((r) => <option key={r.itemId} value={r.itemId}>{r.itemCode} · {r.itemName}</option>)}
          </Select>
        </Field>
        {chosen && <p className="text-sm text-muted-foreground sm:col-span-2">Now: {chosen.quantity} {chosen.unit} in all, {chosen.packedPacks} packed packs, {chosen.looseQty} loose.</p>}
        <Field label="What to do" htmlFor="po-kind" error={fe.kind}>
          <Select id="po-kind" value={kind} onChange={(e) => setKind(e.target.value as "break" | "classify")}>
            <option value="break">Open packs into loose stock</option>
            <option value="classify">Count loose stock into packs</option>
          </Select>
        </Field>
        <Field label="Packs" htmlFor="po-packs" error={fe.packs} hint="Whole packs only."><Input id="po-packs" inputMode="numeric" value={packs} onChange={(e) => setPacks(e.target.value)} /></Field>
        {confirm.error && !Object.keys(fe).length && <Alert tone="error" className="sm:col-span-2">{errorMessage(confirm.error)}</Alert>}
        <div className="sm:col-span-2"><Button loading={confirm.isPending} disabled={!item || !/^\d+$/.test(packs)} onClick={() => confirm.mutate()}>Confirm</Button></div>
      </Card>
      <Card className="overflow-x-auto">
        <h2 className="border-b px-4 py-3 font-medium">Conversions made</h2>
        {(history.data?.conversions ?? []).length === 0 ? (
          <EmptyState icon={<PackageOpen />} title="No conversion yet">Opened and counted packs show here.</EmptyState>
        ) : (
          <Table>
            <THead><tr><TH>Branch</TH><TH>Item</TH><TH>What</TH><TH className="text-right">Packs</TH><TH className="text-right">Loose quantity</TH></tr></THead>
            <tbody>
              {(history.data?.conversions ?? []).map((c) => (
                <TR key={c.id}><TD>{branchName(c.branchId)}</TD><TD>{names.get(c.itemId) ?? c.itemId}</TD><TD>{c.kind === "break" ? "Opened" : "Counted into packs"}</TD>
                  <TD className="text-right tabular-nums">{c.packs} × {c.packSize} {c.baseUnit}</TD><TD className="text-right tabular-nums">{c.looseQty} {c.baseUnit}</TD></TR>
              ))}
            </tbody>
          </Table>
        )}
      </Card>
    </div>
  );
}
