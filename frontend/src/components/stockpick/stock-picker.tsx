"use client";

import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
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
 *   - StockPicker lists what a branch can send out on a date. Item names and the negative-stock
 *     rule come from GET /inventory/product-stock. Manufacturer and pack balances come from
 *     GET /inventory/maker-stock for the chosen branch and, when named, the godown. Unassigned
 *     stock stays its own row and is never given to a manufacturer. It never decides stock:
 *     posting does.
 *   - LineChooser names the approved manufacturer and pack of the item (required where the product
 *     says so) and gives the exact quantity in the item's unit, from packs or another unit.
 *     Outward offers only pairs that hold stock, unless the sale may go below zero.
 *   - PackOpeningView confirms classify or break through POST /inventory/pack-conversions with one
 *     request identity, and lists the conversions made.
 */

export type StockRow = {
  itemId: string; itemCode: string; itemName: string; unit: string; productId: string | null; productCode: string | null;
  manufacturerId: string | null; linked: boolean; quantity: string; negativeOpen: boolean; packedPacks: string; looseQty: string; allowLooseSale: boolean;
};
type StockResponse = { branchId: string; asOf: string; purpose: string; rows: StockRow[] };

export type MakerStockRow = {
  itemId: string; manufacturerId: string | null; packId: string | null; godownId: string | null; quantity: string; unassigned: boolean;
};
type MakerStockResponse = { branchId: string; asOf: string; rows: MakerStockRow[] };

export type Picked = { row: StockRow; quantity: string; note: string; manufacturerId: string | null; packId: string | null; godownId?: string | null; godownName?: string };
type SaleItem = { id: string; code: string; name: string; unit: string; hsn?: string; kind?: "goods" | "service" };
type GodownStockRow = { itemId: string; godownId: string | null; godownCode: string | null; quantity: string; unassigned: boolean };
const isServiceItem = (it: { kind?: string; hsn?: string }) => it.kind === "service" || (!it.kind && !!it.hsn?.startsWith("99"));
const asServiceRow = (it: SaleItem): StockRow => ({
  itemId: it.id, itemCode: it.code, itemName: it.name, unit: it.unit, productId: null, productCode: null, manufacturerId: null, linked: false,
  quantity: "0", negativeOpen: false, packedPacks: "0", looseQty: "0", allowLooseSale: true,
});

const positive = (q: string) => Number(q) > 0;

function sumQty(rows: MakerStockRow[]): string {
  const milli = rows.reduce((n, r) => n + Math.round(Number(r.quantity) * 1000), 0);
  const frac = String(Math.abs(milli) % 1000).padStart(3, "0").replace(/0+$/, "");
  return `${milli < 0 ? "-" : ""}${Math.trunc(Math.abs(milli) / 1000)}${frac ? "." + frac : ""}`;
}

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

function useMakerStock(branchId: string, asOf: string | undefined, godownId: string | undefined, enabled = true) {
  const { companyId } = useCompany();
  const q = new URLSearchParams({ branch: branchId });
  if (asOf) q.set("asOf", asOf);
  if (godownId) q.set("godown", godownId);
  return useQuery({
    queryKey: ["maker-stock", companyId, branchId, asOf, godownId ?? ""],
    queryFn: ({ signal }) => api<MakerStockResponse>(`/c/${companyId}/inventory/maker-stock?${q}`, { signal }),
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

type ChooserState = { maker: string; pack: string; packs: string; qty: string; unit: string };

/** The line a chooser state makes, or why it makes none. */
export function chooseLine(o: PickOptions, st: ChooserState): [LineChoice | null, string | null] {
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
 * Duet D2.4: the approved manufacturer, pack and quantity of one item (GET /pick-options/{item}).
 * With Manufacturer Required a manufacturer must be chosen. A quantity is typed either as a
 * number of packs or in any unit that converts exactly to the item's unit.
 */
export function LineChooser({ itemId, balances, outward, negativeOpen, presetMaker, unassignedOnly, onChange }: {
  itemId: string; balances?: MakerStockRow[]; outward?: boolean; negativeOpen?: boolean; presetMaker?: string | null; unassignedOnly?: boolean;
  onChange: (c: LineChoice | null, problem: string | null) => void;
}) {
  const { companyId } = useCompany();
  const opts = useQuery({
    queryKey: ["pick-options", companyId, itemId],
    queryFn: ({ signal }) => api<PickOptions>(`/c/${companyId}/pick-options/${itemId}`, { signal }),
  });
  const [st, setSt] = useState({ maker: unassignedOnly ? "" : (presetMaker ?? ""), pack: "", packs: "1", qty: "", unit: "" });
  const o = opts.data;
  const held = (balances ?? []).filter((r) => r.itemId === itemId && positive(r.quantity));
  const stockOnly = !!outward && !negativeOpen;
  const makers = unassignedOnly ? [] : (o?.manufacturers ?? []).filter((m) => !stockOnly || held.some((r) => r.manufacturerId === m.id));
  const unassignedQty = sumQty(held.filter((r) => r.unassigned || r.manufacturerId === null));
  const { maker, pack, packs, qty, unit } = st;
  const chosen = makers.find((m) => m.id === maker);
  const packsHeld = (chosen?.packs ?? []).filter((x) => !stockOnly || held.some((r) => r.manufacturerId === chosen?.id && r.packId === x.id));
  const p = packsHeld.find((x) => x.id === pack) ?? chosen?.packs.find((x) => x.id === pack);
  const view = o ? { ...o, manufacturers: makers } : null;
  const [choice, problem] = view ? chooseLine(view, st) : [null, null];
  // Each change answers the parent at once with the new choice (or why there is none).
  const update = (patch: Partial<typeof st>) => {
    const next = { ...st, ...patch };
    setSt(next);
    if (view) onChange(...chooseLine(view, next));
  };
  const makerKey = makers.map((m) => m.id).join();
  const packKey = packsHeld.map((x) => x.id).join();
  const offerKey = o ? `${makerKey}|${packKey}|${unassignedQty}|${presetMaker ?? ""}|${unassignedOnly ? "1" : "0"}` : "";
  const [seenOffer, setSeenOffer] = useState("");
  if (o && offerKey !== seenOffer) {
    setSeenOffer(offerKey);
    let next = st;
    if (!unassignedOnly) {
      if (presetMaker && !next.maker) next = { ...next, maker: presetMaker };
      // One valid manufacturer. Unassigned stock stays unnamed and is never taken as that manufacturer.
      if (!next.maker && makers.length === 1 && !positive(unassignedQty)) {
        next = { ...next, maker: makers[0].id, pack: "" };
      }
      const chosenNow = makers.find((m) => m.id === next.maker);
      const onePack = (chosenNow?.packs ?? []).filter((x) => !stockOnly || held.some((r) => r.manufacturerId === chosenNow?.id && r.packId === x.id));
      if (chosenNow && !next.pack && onePack.length === 1) next = { ...next, pack: onePack[0].id };
    }
    if (next.maker !== st.maker || next.pack !== st.pack) setSt(next);
  }
  const stamp = `${choice?.quantity ?? ""}|${choice?.manufacturerId ?? ""}|${choice?.packId ?? ""}|${problem ?? ""}`;
  const seenStamp = useRef("");
  useEffect(() => {
    if (!view || stamp === seenStamp.current) return;
    seenStamp.current = stamp;
    onChange(choice, problem);
    // Parent hears the auto-selected line after the offered set is applied.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [stamp, view]);
  if (opts.isError) return <Alert tone="error">{errorMessage(opts.error)}</Alert>;
  if (!o) return null;
  return (
    <div className="grid gap-2 sm:grid-cols-3" data-testid="line-chooser">
      {outward && positive(unassignedQty) && (
        <p className="text-sm text-muted-foreground sm:col-span-3" data-testid="unassigned-stock">Unassigned: {unassignedQty} {o.unit}. This quantity is not a manufacturer&apos;s stock.</p>
      )}
      {unassignedOnly && o.manufacturerRequired && (
        <Alert tone="error" className="sm:col-span-3">Unassigned stock is not a manufacturer&apos;s stock. Choose a manufacturer that holds stock.</Alert>
      )}
      {makers.length > 0 && (
        <Field label={o.manufacturerRequired ? "Manufacturer (required)" : "Manufacturer"} htmlFor="lc-maker">
          <Select id="lc-maker" value={maker} onChange={(e) => update({ maker: e.target.value, pack: "" })}>
            <option value="">{o.manufacturerRequired ? "Choose" : "Not named"}</option>
            {makers.map((m) => <option key={m.id} value={m.id}>{m.name}{stockOnly ? ` · ${sumQty(held.filter((r) => r.manufacturerId === m.id))} ${o.unit}` : ""}</option>)}
          </Select>
        </Field>
      )}
      {o.manufacturerRequired && makers.length === 0 && !unassignedOnly && (
        <Alert tone="error" className="sm:col-span-3">{stockOnly ? "No manufacturer of this item holds stock here." : "This product needs a manufacturer, but none is approved for it yet."}</Alert>
      )}
      {chosen && packsHeld.length > 0 && (
        <Field label="Pack" htmlFor="lc-pack">
          <Select id="lc-pack" value={pack} onChange={(e) => update({ pack: e.target.value })}>
            <option value="">Loose, by quantity</option>
            {packsHeld.map((x) => <option key={x.id} value={x.id}>{x.name} ({x.quantity} {x.unit}{x.itemQuantity && x.unit !== o.unit ? ` = ${x.itemQuantity} ${o.unit}` : ""}){stockOnly ? ` · ${sumQty(held.filter((r) => r.manufacturerId === chosen.id && r.packId === x.id))} ${o.unit}` : ""}</option>)}
          </Select>
        </Field>
      )}
      {p ? (
        <Field label="Packs" htmlFor="lc-packs"><Input id="lc-packs" inputMode="numeric" value={packs} onChange={(e) => update({ packs: e.target.value })} /></Field>
      ) : (
        <>
          <Field label="Quantity" htmlFor="lc-qty"><Input id="lc-qty" inputMode="decimal" value={qty} onChange={(e) => update({ qty: e.target.value })} /></Field>
          <Field label="In unit" htmlFor="lc-unit">
            <Select id="lc-unit" value={unit || o.unit} onChange={(e) => update({ unit: e.target.value })}>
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
 * Duet D2.5: the manufacturer and pack of one voucher line, chosen in place on a draft line
 * (existing, made from an order, or billing an older challan line saved without them). Only the
 * product's approved manufacturers and packs are offered. A challan line that has them keeps
 * them: the choice is then shown, not offered.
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

/** A dialog that picks one item of a branch, with its manufacturer, pack and exact quantity. */
export function StockPicker({ branchId, asOf, purpose, godownId, onPick, onClose }: {
  branchId: string; asOf?: string; purpose: "sale" | "transfer" | "inward"; godownId?: string; onPick: (p: Picked) => void; onClose: () => void;
}) {
  const { companyId } = useCompany();
  const sale = purpose === "sale";
  const stock = useStock(branchId, purpose, asOf);
  const makers = useMakerStock(branchId, asOf, godownId, purpose !== "inward");
  const allGoods = useStock(branchId, "inward", asOf, sale);
  const godownStock = useQuery({
    queryKey: ["godown-stock", companyId, branchId, asOf ?? ""],
    queryFn: ({ signal }) => api<{ rows: GodownStockRow[] }>(`/c/${companyId}/inventory/godown-stock?branch=${branchId}${asOf ? `&asOf=${asOf}` : ""}`, { signal }),
    enabled: sale && !!branchId,
  });
  const godownNames = useQuery({
    queryKey: ["godowns", companyId, branchId],
    queryFn: ({ signal }) => api<{ godowns: { id: string; code: string; name: string; active: boolean }[] }>(`/c/${companyId}/places/godowns?branch=${branchId}`, { signal }),
    enabled: sale && !!branchId,
  });
  const [search, setSearch] = useState("");
  const [order, setOrder] = useState<"item" | "maker">("item");
  const [makerFilter, setMakerFilter] = useState<string | "unassigned" | "">("");
  const [row, setRow] = useState<StockRow | null>(null);
  const [choice, setChoice] = useState<LineChoice | null>(null);
  const [godownPick, setGodownPick] = useState("");
  const saleItems = useQuery({
    queryKey: ["sale-pick-items", companyId, search],
    queryFn: ({ signal }) => api<{ items: SaleItem[] }>(`/c/${companyId}/sales/invoices/items?q=${encodeURIComponent(search)}`, { signal }),
    enabled: sale && !!branchId,
  });
  const balances = makers.data?.rows ?? [];
  const outward = purpose !== "inward";
  const heldItems = new Set(balances.filter((b) => positive(b.quantity)).map((b) => b.itemId));
  const godownHeld = new Set((godownStock.data?.rows ?? []).filter((r) => positive(r.quantity)).map((r) => r.itemId));
  const stockedGoods = (id: string, negativeOpen = false) => negativeOpen || godownHeld.has(id) || heldItems.has(id) || (!godownStock.isSuccess && (stock.data?.rows ?? []).some((r) => r.itemId === id && (positive(r.quantity) || r.negativeOpen)));
  const serviceRows = (saleItems.data?.items ?? []).filter(isServiceItem).map(asServiceRow);
  const blockedGoods = sale && search
    ? (allGoods.data?.rows ?? []).filter((r) => !stockedGoods(r.itemId, r.negativeOpen) && `${r.itemCode} ${r.itemName}`.toLowerCase().includes(search.toLowerCase()))
    : [];
  const blockedIds = new Set(blockedGoods.map((r) => r.itemId));
  const serviceIds = new Set(serviceRows.map((r) => r.itemId));
  const itemRows = [
    ...(stock.data?.rows ?? []).filter((r) => {
      if (search && !`${r.itemCode} ${r.itemName}`.toLowerCase().includes(search.toLowerCase())) return false;
      if (!outward) return true;
      if (sale && !stockedGoods(r.itemId, r.negativeOpen)) return false;
      if (godownId && !heldItems.has(r.itemId) && !(purpose === "sale" && r.negativeOpen)) return false;
      if (makerFilter === "unassigned") return balances.some((b) => b.itemId === r.itemId && (b.unassigned || b.manufacturerId === null) && positive(b.quantity));
      if (makerFilter) return balances.some((b) => b.itemId === r.itemId && b.manufacturerId === makerFilter && positive(b.quantity));
      return true;
    }),
    ...(sale && order === "item" && !makerFilter ? serviceRows.filter((r) => !search || `${r.itemCode} ${r.itemName}`.toLowerCase().includes(search.toLowerCase())) : []),
    ...blockedGoods,
  ];
  const itemIds = [...new Set([...(stock.data?.rows ?? []).map((r) => r.itemId), ...(sale ? (allGoods.data?.rows ?? []).map((r) => r.itemId) : [])])];
  const optionQueries = useQueries({
    queries: itemIds.map((id) => ({
      queryKey: ["pick-options", companyId, id],
      queryFn: ({ signal }: { signal: AbortSignal }) => api<PickOptions>(`/c/${companyId}/pick-options/${id}`, { signal }),
      enabled: outward && itemIds.length > 0,
    })),
  });
  const makerNames = new Map<string, string>();
  const packNames = new Map<string, string>();
  for (const q of optionQueries) {
    for (const m of q.data?.manufacturers ?? []) {
      makerNames.set(m.id, m.name);
      for (const p of m.packs) packNames.set(p.id, p.name);
    }
  }
  const makerChoices = [...new Set(balances.filter((b) => b.manufacturerId && positive(b.quantity)).map((b) => b.manufacturerId as string))];
  const idleMakers = sale && search
    ? [...makerNames.keys()].filter((id) => !makerChoices.includes(id) && (makerNames.get(id) ?? "").toLowerCase().includes(search.toLowerCase()))
    : [];
  const shownMakers = makerChoices.filter((id) => !search || (makerNames.get(id) ?? "Manufacturer").toLowerCase().includes(search.toLowerCase()) || order !== "maker");
  const hasUnassigned = balances.some((b) => (b.unassigned || b.manufacturerId === null) && positive(b.quantity));
  const godownChoicesFor = (itemId: string) => {
    const rows = (godownStock.data?.rows ?? []).filter((r) => r.itemId === itemId && positive(r.quantity));
    const source = rows.length ? rows : balances.filter((b) => b.itemId === itemId && positive(b.quantity)).map((b) => ({ itemId: b.itemId, godownId: b.godownId, godownCode: null as string | null, quantity: b.quantity, unassigned: b.unassigned || !b.godownId }));
    const grouped = new Map<string, { id: string; godownId: string | null; label: string; quantity: string }>();
    for (const r of source) {
      const id = r.godownId ?? "unassigned";
      const named = godownNames.data?.godowns.find((g) => g.id === r.godownId);
      const prev = grouped.get(id);
      const quantity = prev ? sumQty([{ quantity: prev.quantity } as MakerStockRow, { quantity: r.quantity } as MakerStockRow]) : r.quantity;
      grouped.set(id, { id, godownId: r.godownId, label: r.unassigned || !r.godownId ? "Not placed" : (named?.name ?? r.godownCode ?? "Godown"), quantity });
    }
    return [...grouped.values()];
  };
  const rowIsService = !!row && serviceIds.has(row.itemId);
  const godownChoices = sale && row && !rowIsService && !godownId ? godownChoicesFor(row.itemId) : [];
  const onlyGodown = godownChoices.length === 1 ? godownChoices[0] : null;
  const chosenGodown = godownChoices.find((g) => g.id === godownPick) ?? onlyGodown;
  const lineBalances = chosenGodown ? balances.filter((b) => (b.godownId ?? "unassigned") === chosenGodown.id) : balances;
  if (outward && !row) {
    if (order === "maker" && !makerFilter && makerChoices.length === 1 && !hasUnassigned) setMakerFilter(makerChoices[0]);
    else if (order === "maker" && !makerFilter && makerChoices.length === 0 && hasUnassigned) setMakerFilter("unassigned");
    else if (order === "item" && itemRows.length === 1 && !blockedIds.has(itemRows[0].itemId)) setRow(itemRows[0]);
    else if (order === "maker" && makerFilter && itemRows.length === 1 && !blockedIds.has(itemRows[0].itemId)) setRow(itemRows[0]);
  }
  const ready = stock.isSuccess && (purpose === "inward" || makers.isSuccess);
  const title = purpose === "sale" ? "Pick from stock to sell" : purpose === "transfer" ? "Pick from stock to transfer" : "Pick an item to receive";
  const unassignedOnly = makerFilter === "unassigned";
  const presetMaker = makerFilter && makerFilter !== "unassigned" ? makerFilter : undefined;
  const needsGodown = sale && !!row && !rowIsService && !godownId && godownChoices.length > 0;
  const canAdd = !!row && !!choice && !blockedIds.has(row.itemId) && (!needsGodown || !!chosenGodown);
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={title} className="max-w-3xl"
      description={purpose === "inward"
        ? "Every item of the branch, including those with no stock."
        : `Manufacturer and pack stock of the branch${godownId ? " godown" : ""}${stock.data ? ` on ${stock.data.asOf.split("-").reverse().join("/")}` : ""}. The voucher still checks stock when it is approved.`}
      footer={<>
        <Button variant="ghost" onClick={onClose}>Cancel</Button>
        <Button disabled={!canAdd} onClick={() => row && choice && canAdd && onPick(sale ? { row, ...choice, godownId: chosenGodown?.godownId ?? godownId ?? null, godownName: chosenGodown?.label ?? "" } : { row, ...choice })}>Add line</Button>
      </>}>
      <div className="space-y-3">
        {(stock.isError || makers.isError) && <Alert tone="error">{errorMessage(stock.error ?? makers.error)}</Alert>}
        {outward && (
          <div className="flex flex-wrap gap-2">
            <Button type="button" size="sm" variant={order === "item" ? "primary" : "outline"} onClick={() => { setOrder("item"); setMakerFilter(""); setRow(null); setChoice(null); }}>Item first</Button>
            <Button type="button" size="sm" variant={order === "maker" ? "primary" : "outline"} onClick={() => { setOrder("maker"); setMakerFilter(""); setRow(null); setChoice(null); }}>Manufacturer first</Button>
          </div>
        )}
        {outward && order === "maker" && (
          <div className="space-y-1" data-testid="maker-first">
            {shownMakers.map((id) => (
              <Button key={id} type="button" size="sm" variant={makerFilter === id ? "primary" : "outline"} className="mr-2"
                onClick={() => { setMakerFilter(id); setRow(null); setChoice(null); setGodownPick(""); }}>
                {makerNames.get(id) ?? "Manufacturer"} · {sumQty(balances.filter((b) => b.manufacturerId === id))}
              </Button>
            ))}
            {idleMakers.map((id) => (
              <span key={id} className="mr-2 inline-flex flex-col">
                <Button type="button" size="sm" variant="outline" disabled className="opacity-50">
                  {makerNames.get(id) ?? "Manufacturer"}
                </Button>
                <span className="text-[0.75rem] text-muted-foreground">This manufacturer has no item with godown stock.</span>
              </span>
            ))}
            {hasUnassigned && (
              <Button type="button" size="sm" variant={makerFilter === "unassigned" ? "primary" : "outline"}
                onClick={() => { setMakerFilter("unassigned"); setRow(null); setChoice(null); }}>
                Unassigned · {sumQty(balances.filter((b) => b.unassigned || b.manufacturerId === null))}
              </Button>
            )}
          </div>
        )}
        <Input aria-label="Search stock" placeholder="Search by code or name" value={search} onChange={(e) => setSearch(e.target.value)} />
        {ready && itemRows.length === 0 ? (
          <EmptyState icon={<Boxes />} title={purpose === "inward" ? "No item yet" : "Nothing to send out"}>
            {purpose === "inward" ? "This branch has no item to receive." : `No item of this branch has stock${purpose === "sale" ? " or may go below zero" : ""} on this date.`}
          </EmptyState>
        ) : (
          <div className="max-h-72 overflow-y-auto">
            <Table>
              <THead><tr><TH>Item</TH><TH className="text-right">Stock</TH><TH className="text-right">Packed</TH><TH className="text-right">Loose</TH><TH /></tr></THead>
              <tbody>
                {itemRows.map((r) => {
                  const blocked = blockedIds.has(r.itemId);
                  const service = serviceIds.has(r.itemId);
                  const held = balances.filter((b) => b.itemId === r.itemId && positive(b.quantity));
                  const shown = outward && godownId ? sumQty(held) : r.quantity;
                  return (
                    <TR key={r.itemId} data-item={r.itemCode} className={`${row?.itemId === r.itemId ? "bg-muted" : ""} ${blocked ? "opacity-50" : ""}`}>
                      <TD>
                        <div className="font-medium">{r.itemName}</div>
                        <div className="text-[0.75rem] text-muted-foreground">{r.itemCode}{service ? " · Service" : r.linked ? ` · ${r.productCode}` : " · not linked to a product"}{blocked ? " · No godown stock" : ""}</div>
                        {outward && held.length > 0 && (
                          <div className="text-[0.75rem] text-muted-foreground" data-testid={`balances-${r.itemCode}`}>
                            {held.map((b) => `${b.unassigned || !b.manufacturerId ? "Unassigned" : (makerNames.get(b.manufacturerId) ?? "Manufacturer")}${b.packId ? ` ${packNames.get(b.packId) ?? "pack"}` : ""} ${b.quantity}`).join(" · ")}
                          </div>
                        )}
                      </TD>
                      <TD className="text-right tabular-nums">{service ? "—" : `${shown} ${r.unit}`}{purpose === "sale" && r.negativeOpen && <Badge tone="warning" className="ml-1">May go below zero</Badge>}</TD>
                      <TD className="text-right tabular-nums">{service ? "—" : r.packedPacks}</TD>
                      <TD className="text-right tabular-nums">{service ? "—" : r.looseQty}{purpose !== "inward" && !service && !r.allowLooseSale && <Badge tone="neutral" className="ml-1">Whole packs only</Badge>}</TD>
                      <TD><Button variant="ghost" size="sm" disabled={blocked} onClick={() => { if (blocked) return; setRow(r); setChoice(null); setGodownPick(""); }}>Choose</Button></TD>
                    </TR>
                  );
                })}
              </tbody>
            </Table>
          </div>
        )}
        {row && (
          <Card className="space-y-2 p-3">
            <div className="text-sm font-medium">{row.itemName}</div>
            {needsGodown && (
              <Field label="Godown" htmlFor="pick-godown">
                <Select id="pick-godown" aria-label="Godown" value={chosenGodown?.id ?? ""} onChange={(e) => { setGodownPick(e.target.value); setChoice(null); }}>
                  <option value="">Choose godown</option>
                  {godownChoices.map((g) => <option key={g.id} value={g.id}>{g.label} · {g.quantity} {row.unit}</option>)}
                </Select>
              </Field>
            )}
            {(!needsGodown || chosenGodown) && (
              <LineChooser key={`${row.itemId}:${makerFilter}:${chosenGodown?.id ?? ""}`} itemId={row.itemId} balances={lineBalances} outward={outward && !rowIsService} negativeOpen={purpose === "sale" && row.negativeOpen}
                presetMaker={presetMaker} unassignedOnly={unassignedOnly} onChange={(c) => setChoice(c)} />
            )}
          </Card>
        )}
      </div>
    </FormDialog>
  );
}

// ---------- Opening packs ----------

type Conversion = { id: string; branchId: string; itemId: string; kind: "classify" | "break"; packs: string; looseQty: string; packSize: string; packUnit: string; baseUnit: string };

export function PackOpeningView({ fresh = false }: { fresh?: boolean }) {
  const { company, companyId, branchId: working, href } = useCompany();
  const router = useRouter();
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
      if (fresh) router.push(href("inventory/packs"));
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
      <PageHeader title={fresh ? "New pack conversion" : "Open or count packs"} description="Open whole packs into loose stock, or count loose stock back into packs. The item's total quantity and value stay the same." />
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
      {!fresh && <Card className="overflow-x-auto">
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
      </Card>}
    </div>
  );
}
