"use client";

import Link from "next/link";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { AlertTriangle, Boxes, Download, History, Link2, Pencil, Plus, Search } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { can } from "@/lib/permissions";
import {
  downloadFile,
  formatAmount,
  formatQty,
  isNegative,
  trimZeros,
  useInventory,
  useInventoryCall,
  type GroupProductChoice,
  type Item,
  type ItemKind,
  type ItemsResponse,
} from "@/lib/inventory";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState, FormDialog, Select, Switch, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { fieldErrors, formError, InventoryPage, Loaded, Pager, Segmented, useDebounced, useSeesCost } from "./shared";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";
import { ItemImportButton } from "./item-import";
import { ChangedCell, ChangedHead } from "@/components/documents/list-columns";
import { ListDateFilter } from "@/components/documents/list-dates";
import { resolveListDates } from "@/lib/list-dates";
import { fieldsOn, labelOf, liveFields } from "@/lib/fields";
import { OrderedFields } from "@/components/documents/ordered-fields";
import { MasterHistoryDialog, type MasterHistoryEntry } from "@/components/documents/master-history";

type StatusFilter = "active" | "inactive" | "all";
type KindFilter = "" | ItemKind;

export function ItemsView() {
  const { companyId, branchId, perms, href } = useCompany();
  const cost = useSeesCost();
  const [search, setSearch] = useState("");
  const [kind, setKind] = useState<KindFilter>("");
  const [status, setStatus] = useState<StatusFilter>("active");
  const [low, setLow] = useState(false);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState("50");
  const [range, setRange] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const q = useDebounced(search.trim());
  const dates = resolveListDates({ range, from, to });
  const params = new URLSearchParams({ q, kind, status, page: String(page), pageSize, from: dates.from, to: dates.to });
  if (low) params.set("low", "1");
  const list = useInventory<ItemsResponse>(`items?${params}`, { keepPrevious: true });
  const [editing, setEditing] = useState<Item | "new" | null>(null);
  const [history, setHistory] = useState<Item | null>(null);
  const historyQuery = useInventory<{ history: MasterHistoryEntry[] }>(history ? `items/${history.id}/history` : "items", { enabled: !!history });
  const canLedger = can(perms, "inventory.stock_ledger", "VIEW", branchId);

  const exportCsv = useMutation({
    mutationFn: () => {
      const p = new URLSearchParams(params);
      p.delete("page");
      return downloadFile(`/c/${companyId}/inventory/items/export?${p}`, branchId);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const reset = <T,>(set: (v: T) => void) => (v: T) => {
    set(v);
    setPage(1);
  };

  return (
    <InventoryPage
      resource="inventory.item"
      title="Items"
      description="What you buy, stock and sell. Goods carry stock at each branch; services do not."
      actions={
        <>
          {list.data?.can.download && (
            <Button variant="outline" loading={exportCsv.isPending} onClick={() => exportCsv.mutate()}>
              <Download />
              Export
            </Button>
          )}
          {list.data?.can.import && <ItemImportButton />}
          {list.data?.can.create && (
            <Button onClick={() => setEditing("new")}>
              <Plus />
              Add item
            </Button>
          )}
        </>
      }
    >
      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b p-4 xl:flex-row xl:items-center">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              aria-label="Search items"
              placeholder="Search by name, code or HSN/SAC…"
              className="h-9 pl-9"
              value={search}
              onChange={(e) => reset(setSearch)(e.target.value)}
            />
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Segmented
              label="Kind"
              value={kind}
              onChange={reset(setKind)}
              options={[
                { value: "", label: "All" },
                { value: "goods", label: "Goods" },
                { value: "service", label: "Services" },
              ]}
            />
            <Segmented
              label="Status"
              value={status}
              onChange={reset(setStatus)}
              options={[
                { value: "active", label: "Active" },
                { value: "inactive", label: "Inactive" },
                { value: "all", label: "All" },
              ]}
            />
            <Button variant={low ? "primary" : "outline"} size="sm" className="h-9" aria-pressed={low} onClick={() => reset(setLow)(!low)}>
              <AlertTriangle />
              Low stock
              {list.data && list.data.lowCount > 0 && <span className="tabular-nums">{list.data.lowCount}</span>}
            </Button>
            <ListDateFilter
              range={range}
              from={from}
              to={to}
              onChange={(next) => {
                setRange(next.range);
                setFrom(next.from);
                setTo(next.to);
                setPage(1);
              }}
            />
          </div>
        </div>
        <Loaded query={list} rows={8}>
          {(data) =>
            data.items.length === 0 ? (
              <EmptyState icon={<Boxes />} title={q || low || kind ? "No item matches these filters" : "No items here yet"}>
                {!q && !low && !kind && data.can.create && "Add the goods you stock and the services you bill."}
              </EmptyState>
            ) : (
              <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                <Table>
                  <THead>
                    <tr>
                      {fieldsOn(liveFields("items"), "list", { cost }).map((f) => (
                        <TH
                          key={f.key}
                          data-field={f.key}
                          className={f.key === "salePrice" || f.key === "purchasePrice" || f.key === "gst" || f.key === "onHand" ? "text-right" : undefined}
                        >
                          {f.label}
                          {f.key === "onHand" && data.stockAt && (
                            <span className="block text-[0.6875rem] font-normal normal-case">at {data.stockAt}</span>
                          )}
                        </TH>
                      ))}
                      <ChangedHead />
                      <TH className="w-12">
                        <span className="sr-only">Edit</span>
                      </TH>
                    </tr>
                  </THead>
                  <tbody>
                    {data.items.map((it) => (
                      <TR key={it.id} className={cn(!it.isActive && "text-muted-foreground")}>
                        {fieldsOn(liveFields("items"), "list", { cost }).map((f) => {
                          if (f.key === "item") {
                            return (
                              <TD key={f.key}>
                                <div className="font-medium">{it.name}</div>
                                <div className="text-[0.75rem] text-muted-foreground">
                                  <code>{it.code}</code> · {it.kind === "service" ? "SAC" : "HSN"} {it.hsn} · per {it.unit}
                                </div>
                                {it.product && (
                                  <div className="mt-1">
                                    <Badge tone="outline" title="Name, kind, HSN, GST rate and unit are set in Product Master">
                                      <Link2 className="size-3" />
                                      Group product {it.product.code}
                                    </Badge>
                                  </div>
                                )}
                              </TD>
                            );
                          }
                          if (f.key === "kind") {
                            return (
                              <TD key={f.key}>
                                <Badge tone={it.kind === "goods" ? "neutral" : "outline"}>{it.kind === "goods" ? "Goods" : "Service"}</Badge>
                              </TD>
                            );
                          }
                          if (f.key === "salePrice") {
                            return <TD key={f.key} className="text-right tabular-nums">{Number(it.salePrice) ? formatAmount(it.salePrice) : "—"}</TD>;
                          }
                          if (f.key === "purchasePrice") {
                            return <TD key={f.key} className="text-right tabular-nums">{Number(it.purchasePrice) ? formatAmount(it.purchasePrice) : "—"}</TD>;
                          }
                          if (f.key === "gst") return <TD key={f.key} className="text-right tabular-nums">{trimZeros(it.gstRate)}%</TD>;
                          if (f.key === "onHand") {
                            return (
                              <TD key={f.key} className="text-right tabular-nums">
                                {it.onHand === null ? (
                                  <span className="text-muted-foreground">—</span>
                                ) : (
                                  <>
                                    {canLedger ? (
                                      <Link
                                        href={href(`inventory/ledger?view=moves&item=${it.id}`)}
                                        className={cn("font-medium hover:underline", isNegative(it.onHand) && "text-destructive")}
                                      >
                                        {formatQty(it.onHand)}
                                      </Link>
                                    ) : (
                                      <span className={cn("font-medium", isNegative(it.onHand) && "text-destructive")}>{formatQty(it.onHand)}</span>
                                    )}
                                    <span className="text-muted-foreground"> {it.unit}</span>
                                    {it.low && (
                                      <div className="mt-1">
                                        <Badge tone="warning">
                                          {branchId ? `Reorder at ${formatQty(it.branchLevels[branchId] ?? it.reorderLevel)}` : "Low at a branch"}
                                        </Badge>
                                      </div>
                                    )}
                                  </>
                                )}
                              </TD>
                            );
                          }
                          if (f.key === "status") {
                            return (
                              <TD key={f.key}>
                                <Badge tone={it.isActive ? "success" : "outline"}>{it.isActive ? "Active" : "Inactive"}</Badge>
                              </TD>
                            );
                          }
                          throw new Error(`missing renderer ${f.key}`);
                        })}
                        <ChangedCell by={it.updatedBy} at={it.updatedAt} createdBy={it.createdBy} createdAt={it.createdAt} />
                        <TD>
                          <Button variant="ghost" size="icon-sm" aria-label={`History of ${it.code}`} onClick={() => setHistory(it)}>
                            <History className="text-muted-foreground" />
                          </Button>
                          {data.can.edit && (
                            <Button variant="ghost" size="icon-sm" aria-label={`Edit ${it.name}`} onClick={() => setEditing(it)}>
                              <Pencil className="text-muted-foreground" />
                            </Button>
                          )}
                        </TD>
                      </TR>
                    ))}
                  </tbody>
                </Table>
                <Pager page={data.page} pageSize={data.pageSize} total={data.total} onPage={setPage} onPageSize={(n) => { setPageSize(String(n)); setPage(1); }} />
              </div>
            )
          }
        </Loaded>
      </Card>
      {editing && list.data && (
        <ItemDialog item={editing === "new" ? null : editing} units={list.data.units} gstRates={list.data.gstRates} onClose={() => setEditing(null)} />
      )}
      {history && <MasterHistoryDialog title={`History of ${history.code}`} history={historyQuery.data?.history} onClose={() => setHistory(null)} />}
    </InventoryPage>
  );
}

function ItemDialog({
  item,
  units,
  gstRates,
  onClose,
}: {
  item: Item | null;
  units: ItemsResponse["units"];
  gstRates: string[];
  onClose: () => void;
}) {
  const { call, refresh } = useInventoryCall();
  const identity = useRequestIdentity();
  const { perms } = useCompany();
  const cost = useSeesCost();
  const branches = perms.company.branches;
  const [code, setCode] = useState(item?.code ?? "");
  const [name, setName] = useState(item?.name ?? "");
  const [kind, setKind] = useState<ItemKind>(item?.kind ?? "goods");
  const [hsn, setHsn] = useState(item?.hsn ?? "");
  const [unit, setUnit] = useState(item?.unit ?? "NOS");
  const [altUnit, setAltUnit] = useState(item?.altUnit ?? "");
  const [altFactor, setAltFactor] = useState(item?.altFactor ?? "");
  const [salePrice, setSalePrice] = useState(item?.salePrice ?? "");
  const [purchasePrice, setPurchasePrice] = useState(item?.purchasePrice ?? "");
  const [gstRate, setGstRate] = useState(item?.gstRate ?? "18.00");
  const [reorderLevel, setReorderLevel] = useState(item ? trimZeros(item.reorderLevel) : "0");
  // Blank: the branch uses the item's level.
  const [levels, setLevels] = useState<Record<string, string>>(() =>
    Object.fromEntries(branches.map((b) => [b.id, item?.branchLevels?.[b.id] !== undefined ? trimZeros(item.branchLevels[b.id]) : ""])),
  );
  const [isActive, setIsActive] = useState(item?.isActive ?? true);
  // PM-02: a new item may be made from a group product; it then takes the product's fields.
  const [fromProduct, setFromProduct] = useState<GroupProductChoice | null>(null);
  const linked = item?.product ?? fromProduct;
  const fixed = !!item?.moved;
  const lockedHint = linked ? `Set in Product Master (${linked.code}).` : undefined;
  const pick = (p: GroupProductChoice | null) => {
    setFromProduct(p);
    if (p) {
      setName(p.name);
      setKind(p.kind);
      setHsn(p.hsn);
      setUnit(p.unit);
      setGstRate(p.gstRate);
    }
  };

  const save = useMutation({
    mutationFn: () => {
      const goods = kind === "goods";
      const body = {
        name,
        kind,
        hsn,
        unit,
        altUnit,
        altFactor,
        salePrice,
        purchasePrice,
        gstRate,
        reorderLevel: goods ? reorderLevel : "0",
        branchLevels: goods ? Object.fromEntries(branches.map((b) => [b.id, levels[b.id]?.trim() ?? ""])) : {},
      };
      if (!item) assertRequestIdentity(true, identity.key);
      return item
        ? call<void>(`items/${item.id}`, "PUT", { ...body, isActive }).then(() => ({ code: item.code }))
        : call<{ id: string; code: string }>("items", "POST", { ...body, code, ...(fromProduct ? { productId: fromProduct.id } : {}) }, { "Idempotency-Key": identity.key });
    },
    onSuccess: ({ code: saved }) => {
      toast.success(item ? `${name} saved.` : `${name} added as ${saved}.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, [
    "code",
    "productId",
    "name",
    "kind",
    "hsn",
    "unit",
    "altUnit",
    "altFactor",
    "salePrice",
    "purchasePrice",
    "gstRate",
    "reorderLevel",
    ...branches.map((b) => `branchLevels.${b.id}`),
  ]);

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={item ? `Edit ${item.name}` : "Add an item"}
      className="max-w-xl"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="item-form" type="submit" loading={save.isPending}>
            {item ? "Save" : "Add item"}
          </Button>
        </>
      }
    >
      <form
        id="item-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        {!item && <GroupProductPicker value={fromProduct} onChange={pick} error={errors.productId} />}
        {item?.product && (
          <Alert tone="info">
            Linked to the group product {item.product.code}. Its name, kind, HSN, GST rate and unit are set in Product Master. Prices, reorder levels
            and status are this company&apos;s.
          </Alert>
        )}
        <OrderedFields
          defs={liveFields("items")}
          opts={{ cost, kind, goods: kind === "goods" }}
          wrapGroup={(group, children) => {
            if (group === "identity") return <div className="grid gap-4 sm:grid-cols-[9rem_minmax(0,1fr)]">{children}</div>;
            if (group === "tax") return <div className="grid gap-4 sm:grid-cols-3">{children}</div>;
            if (group === "price") return <div className={cn("grid gap-4", kind === "goods" ? "sm:grid-cols-3" : "sm:grid-cols-2")}>{children}</div>;
            return <>{children}</>;
          }}
          render={{
            kind: () => (
              <Field label={labelOf(liveFields("items"), "kind")} htmlFor="it-kind" error={errors.kind} hint={lockedHint ?? (fixed ? "Fixed: this item has stock movements." : undefined)}>
                <Segmented
                  label="Kind"
                  value={kind}
                  onChange={(v) => {
                    if (fixed || linked) return;
                    setKind(v);
                    if (v === "service" && unit === "NOS") setUnit("JOB");
                    if (v === "goods" && unit === "JOB") setUnit("NOS");
                  }}
                  className={cn((fixed || linked) && "pointer-events-none opacity-60")}
                  options={[
                    { value: "goods", label: "Goods — carries stock" },
                    { value: "service", label: "Service" },
                  ]}
                />
              </Field>
            ),
            code: () => (
              <Field label={labelOf(liveFields("items"), "code")} htmlFor="it-code" error={errors.code} hint={item ? "Fixed" : "Blank for the next number"}>
                <Input id="it-code" className="font-mono uppercase" maxLength={20} disabled={!!item} placeholder={kind === "goods" ? "ITM009" : "SRV002"} value={code} aria-invalid={!!errors.code} onChange={(e) => setCode(e.target.value.toUpperCase())} />
              </Field>
            ),
            name: () => (
              <Field label={labelOf(liveFields("items"), "name")} htmlFor="it-name" error={errors.name} hint={lockedHint}>
                <Input id="it-name" required maxLength={120} autoFocus={!linked} disabled={!!linked} value={name} aria-invalid={!!errors.name} onChange={(e) => setName(e.target.value)} />
              </Field>
            ),
            hsn: () => (
              <Field label={kind === "service" ? "SAC code" : labelOf(liveFields("items"), "hsn")} htmlFor="it-hsn" error={errors.hsn} hint={lockedHint ?? (kind === "service" ? "Starts with 99." : "4, 6 or 8 digits.")}>
                <Input id="it-hsn" required disabled={!!linked} inputMode="numeric" className="font-mono" maxLength={8} placeholder={kind === "service" ? "9965" : "7306"} value={hsn} aria-invalid={!!errors.hsn} onChange={(e) => setHsn(e.target.value.replace(/\D/g, ""))} />
              </Field>
            ),
            unit: () => (
              <Field label={labelOf(liveFields("items"), "unit")} htmlFor="it-unit" error={errors.unit} hint={lockedHint ?? (fixed ? "Fixed: stock is counted in it." : "From the group's Units of measure list. An e-invoice sends the matching GST unit, which can differ: PKT goes as PAC, and a code GST does not list goes as OTH.")}>
                <Input id="it-unit" required list="it-units" className="uppercase" maxLength={8} disabled={fixed || !!linked} value={unit} aria-invalid={!!errors.unit} onChange={(e) => setUnit(e.target.value.toUpperCase().replace(/[^A-Z]/g, ""))} />
                <datalist id="it-units">
                  {units.map((u) => (
                    <option key={u.code} value={u.code}>{u.name}</option>
                  ))}
                </datalist>
              </Field>
            ),
            altUnit: () => (
              <Field label={labelOf(liveFields("items"), "altUnit")} htmlFor="it-alt-unit" error={errors.altUnit} hint="Optional. Invoice lines can take quantity in this unit too.">
                <Input id="it-alt-unit" list="it-units" className="uppercase" maxLength={8} value={altUnit} aria-invalid={!!errors.altUnit} onChange={(e) => setAltUnit(e.target.value.toUpperCase().replace(/[^A-Z]/g, ""))} />
              </Field>
            ),
            altFactor: () => (
              <Field label={`1 ${altUnit || "alternate"} =`} htmlFor="it-alt-factor" error={errors.altFactor} hint={unit ? `In ${unit}.` : undefined}>
                <Input id="it-alt-factor" inputMode="decimal" className="text-right tabular-nums" placeholder="50" value={altFactor} aria-invalid={!!errors.altFactor} onChange={(e) => setAltFactor(e.target.value)} />
              </Field>
            ),
            gstRate: () => (
              <Field label={labelOf(liveFields("items"), "gstRate")} htmlFor="it-gst" error={errors.gstRate} hint={lockedHint}>
                <Select id="it-gst" disabled={!!linked} value={gstRate} aria-invalid={!!errors.gstRate} onChange={(e) => setGstRate(e.target.value)}>
                  {gstRates.map((r) => (
                    <option key={r} value={r}>{trimZeros(r)}%</option>
                  ))}
                </Select>
              </Field>
            ),
            salePrice: () => (
              <Field label={labelOf(liveFields("items"), "salePrice")} htmlFor="it-sale" error={errors.salePrice} hint="Before GST.">
                <Input id="it-sale" inputMode="decimal" className="text-right tabular-nums" placeholder="0.00" value={salePrice} aria-invalid={!!errors.salePrice} onChange={(e) => setSalePrice(e.target.value)} />
              </Field>
            ),
            purchasePrice: () => (
              <Field label={labelOf(liveFields("items"), "purchasePrice")} htmlFor="it-buy" error={errors.purchasePrice} hint={kind === "goods" ? "Values stock." : "Before GST."}>
                <Input id="it-buy" inputMode="decimal" className="text-right tabular-nums" placeholder="0.00" value={purchasePrice} aria-invalid={!!errors.purchasePrice} onChange={(e) => setPurchasePrice(e.target.value)} />
              </Field>
            ),
            reorder: () => (
              <Field label={labelOf(liveFields("items"), "reorder")} htmlFor="it-reorder" error={errors.reorderLevel} hint={`In ${unit || "units"}; 0 for none.`}>
                <Input id="it-reorder" inputMode="decimal" className="text-right tabular-nums" value={reorderLevel} aria-invalid={!!errors.reorderLevel} onChange={(e) => setReorderLevel(e.target.value)} />
              </Field>
            ),
          }}
        />
        {kind === "goods" && branches.length > 1 && (
          <fieldset className="space-y-3 rounded-lg border p-3">
            <legend className="px-1 text-sm font-medium">Reorder level by branch</legend>
            <p className="text-[0.8125rem] text-muted-foreground">
              Leave a branch blank to use the level above wherever it has held this item. Enter 0 to stop watching stock at a branch.
            </p>
            <div className="grid gap-3 sm:grid-cols-2">
              {branches.map((b) => (
                <Field key={b.id} label={b.name} htmlFor={`it-level-${b.id}`} error={errors[`branchLevels.${b.id}`]}>
                  <Input
                    id={`it-level-${b.id}`}
                    inputMode="decimal"
                    className="text-right tabular-nums"
                    placeholder={trimZeros(reorderLevel || "0")}
                    value={levels[b.id] ?? ""}
                    aria-invalid={!!errors[`branchLevels.${b.id}`]}
                    onChange={(e) => setLevels((l) => ({ ...l, [b.id]: e.target.value }))}
                  />
                </Field>
              ))}
            </div>
          </fieldset>
        )}
        {item && (
          <div className="flex items-start justify-between gap-4 rounded-lg border p-3">
            <div>
              <label htmlFor="it-active" className="text-sm font-medium">
                Active
              </label>
              <p className="text-[0.8125rem] text-muted-foreground">
                An inactive item keeps its documents and stock history, but cannot be put on new documents.
              </p>
            </div>
            <Switch id="it-active" checked={isActive} onCheckedChange={setIsActive} />
          </div>
        )}
        {item && item.onHand !== null && isNegative(item.onHand) && (
          <Alert tone="error">Stock of this item is below zero. Approve a stock adjustment after counting it.</Alert>
        )}
      </form>
    </FormDialog>
  );
}

/** PM-02: choose a group product to make the new item from, or leave it blank for a company-only item. */
function GroupProductPicker({
  value,
  onChange,
  error,
}: {
  value: GroupProductChoice | null;
  onChange: (p: GroupProductChoice | null) => void;
  error?: string;
}) {
  const [search, setSearch] = useState("");
  const q = useDebounced(search.trim());
  const list = useInventory<{ products: GroupProductChoice[] }>(`items/group-products?${new URLSearchParams({ q })}`, { keepPrevious: true });
  if (value) {
    return (
      <Field label="Group product" htmlFor="it-product" error={error}>
        <div className="flex items-center justify-between gap-3 rounded-lg border p-3">
          <div>
            <div className="text-sm font-medium">{value.name}</div>
            <div className="text-[0.75rem] text-muted-foreground">
              <code>{value.code}</code> · {value.kind === "service" ? "SAC" : "HSN"} {value.hsn} · {trimZeros(value.gstRate)}% · per {value.unit}
            </div>
          </div>
          <Button id="it-product" variant="ghost" size="sm" onClick={() => onChange(null)}>
            Clear
          </Button>
        </div>
      </Field>
    );
  }
  const options = list.data?.products ?? [];
  if (!q && list.data && options.length === 0) return null; // the group has no product this company lacks
  return (
    <Field label="Group product" htmlFor="it-product" error={error} hint="Optional. The item then takes the product's name, HSN, GST rate and unit.">
      <Input
        id="it-product"
        type="search"
        placeholder="Search the group's products by name or code…"
        value={search}
        onChange={(e) => setSearch(e.target.value)}
      />
      {options.length > 0 && (
        <ul className="mt-2 max-h-40 overflow-y-auto rounded-lg border" aria-label="Group products">
          {options.map((p) => (
            <li key={p.id}>
              <button
                type="button"
                className="flex w-full items-center justify-between gap-3 px-3 py-2 text-left text-sm hover:bg-muted"
                onClick={() => onChange(p)}
              >
                <span>{p.name}</span>
                <code className="text-[0.75rem] text-muted-foreground">{p.code}</code>
              </button>
            </li>
          ))}
        </ul>
      )}
    </Field>
  );
}
