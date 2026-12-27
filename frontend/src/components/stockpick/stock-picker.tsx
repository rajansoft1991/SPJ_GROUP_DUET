"use client";

import { useState } from "react";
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
 *   - PackChoice lets the user name the manufacturer and pack of a linked product and gives the
 *     base quantity of a number of packs, from the product's own manufacturers and packs.
 *   - PackOpeningView confirms classify or break through POST /inventory/pack-conversions with one
 *     request identity, and lists the conversions made.
 */

export type StockRow = {
  itemId: string; itemCode: string; itemName: string; unit: string; productId: string | null; productCode: string | null;
  manufacturerId: string | null; linked: boolean; quantity: string; negativeOpen: boolean; packedPacks: string; looseQty: string; allowLooseSale: boolean;
};
type StockResponse = { branchId: string; asOf: string; purpose: string; rows: StockRow[] };
type Maker = { manufacturer: { id: string; code: string; name: string }; active: boolean; packs: { id: string; code: string; name: string; quantity: string; unit: string; active: boolean }[] };

export type Picked = { row: StockRow; quantity: string; note: string };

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
  const [w, f = ""] = packSize.split(".");
  const milli = BigInt(w) * BigInt(1000) + BigInt((f + "000").slice(0, 3));
  const total = milli * BigInt(packs);
  const k = BigInt(1000);
  const frac = (total % k).toString().padStart(3, "0").replace(/0+$/, "");
  return (total / k).toString() + (frac ? "." + frac : "");
}

export function PackChoice({ productId, onQuantity }: { productId: string; onQuantity: (qty: string, note: string) => void }) {
  const { companyId } = useCompany();
  const makers = useQuery({
    queryKey: ["product-makers", companyId, productId],
    queryFn: ({ signal }) => api<{ manufacturers: Maker[] }>(`/c/${companyId}/masters/products/${productId}/manufacturers`, { signal }),
  });
  const [maker, setMaker] = useState("");
  const [pack, setPack] = useState("");
  const [count, setCount] = useState("1");
  const active = (makers.data?.manufacturers ?? []).filter((m) => m.active);
  const chosen = active.find((m) => m.manufacturer.id === maker);
  const p = chosen?.packs.find((x) => x.id === pack);
  const qty = p ? packQuantity(p.quantity, count) : null;
  if (!makers.data || active.length === 0) return null;
  return (
    <div className="grid gap-2 sm:grid-cols-4" data-testid="pack-choice">
      <Field label="Manufacturer" htmlFor="pc-maker">
        <Select id="pc-maker" value={maker} onChange={(e) => { setMaker(e.target.value); setPack(""); }}>
          <option value="">Not named</option>
          {active.map((m) => <option key={m.manufacturer.id} value={m.manufacturer.id}>{m.manufacturer.name}</option>)}
        </Select>
      </Field>
      <Field label="Pack" htmlFor="pc-pack">
        <Select id="pc-pack" value={pack} disabled={!chosen} onChange={(e) => setPack(e.target.value)}>
          <option value="">Choose</option>
          {(chosen?.packs ?? []).filter((x) => x.active).map((x) => <option key={x.id} value={x.id}>{x.name} ({x.quantity} {x.unit})</option>)}
        </Select>
      </Field>
      <Field label="Packs" htmlFor="pc-count"><Input id="pc-count" inputMode="numeric" value={count} onChange={(e) => setCount(e.target.value)} /></Field>
      <div className="flex items-end">
        <Button type="button" variant="outline" disabled={!qty} onClick={() => qty && chosen && p && onQuantity(qty, `${chosen.manufacturer.name}, ${count} × ${p.name}`)}>
          Use {qty ?? "…"}
        </Button>
      </div>
    </div>
  );
}

/** A dialog that picks one item a branch can send out, with its quantity. */
export function StockPicker({ branchId, asOf, purpose, onPick, onClose }: { branchId: string; asOf?: string; purpose: "sale" | "transfer"; onPick: (p: Picked) => void; onClose: () => void }) {
  const stock = useStock(branchId, purpose, asOf);
  const [search, setSearch] = useState("");
  const [row, setRow] = useState<StockRow | null>(null);
  const [qty, setQty] = useState("");
  const [note, setNote] = useState("");
  const rows = (stock.data?.rows ?? []).filter((r) => !search || `${r.itemCode} ${r.itemName}`.toLowerCase().includes(search.toLowerCase()));
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={purpose === "sale" ? "Pick from stock to sell" : "Pick from stock to transfer"} className="max-w-3xl"
      description={`Stock of the branch${stock.data ? ` on ${stock.data.asOf.split("-").reverse().join("/")}` : ""}. The bill still checks stock when it is approved.`}
      footer={<>
        <Button variant="ghost" onClick={onClose}>Cancel</Button>
        <Button disabled={!row || !/^\d+(\.\d{1,3})?$/.test(qty) || Number(qty) <= 0} onClick={() => row && onPick({ row, quantity: qty, note })}>Add line</Button>
      </>}>
      <div className="space-y-3">
        {stock.isError && <Alert tone="error">{errorMessage(stock.error)}</Alert>}
        <Input aria-label="Search stock" placeholder="Search by code or name" value={search} onChange={(e) => setSearch(e.target.value)} />
        {stock.isSuccess && rows.length === 0 ? (
          <EmptyState icon={<Boxes />} title="Nothing to send out">No item of this branch has stock{purpose === "sale" ? " or may go below zero" : ""} on this date.</EmptyState>
        ) : (
          <div className="max-h-72 overflow-y-auto">
            <Table>
              <THead><tr><TH>Item</TH><TH className="text-right">Stock</TH><TH className="text-right">Packed</TH><TH className="text-right">Loose</TH><TH /></tr></THead>
              <tbody>
                {rows.map((r) => (
                  <TR key={r.itemId} data-item={r.itemCode} className={row?.itemId === r.itemId ? "bg-muted" : ""}>
                    <TD><div className="font-medium">{r.itemName}</div><div className="text-[0.75rem] text-muted-foreground">{r.itemCode}{r.linked ? ` · ${r.productCode}` : " · not linked to a product"}</div></TD>
                    <TD className="text-right tabular-nums">{r.quantity} {r.unit}{r.negativeOpen && <Badge tone="warning" className="ml-1">May go below zero</Badge>}</TD>
                    <TD className="text-right tabular-nums">{r.packedPacks}</TD>
                    <TD className="text-right tabular-nums">{r.looseQty}{!r.allowLooseSale && <Badge tone="neutral" className="ml-1">Whole packs only</Badge>}</TD>
                    <TD><Button variant="ghost" size="sm" onClick={() => { setRow(r); setQty(""); setNote(""); }}>Choose</Button></TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          </div>
        )}
        {row && (
          <Card className="space-y-2 p-3">
            <div className="text-sm font-medium">{row.itemName}</div>
            {row.productId && <PackChoice productId={row.productId} onQuantity={(q, n) => { setQty(q); setNote(n); }} />}
            <Field label={`Quantity (${row.unit})`} htmlFor="sp-qty"><Input id="sp-qty" inputMode="decimal" value={qty} onChange={(e) => setQty(e.target.value)} /></Field>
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
