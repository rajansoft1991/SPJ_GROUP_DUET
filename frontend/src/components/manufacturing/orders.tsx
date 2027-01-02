"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Factory, Plus, Search } from "lucide-react";
import { toast } from "sonner";
import {
  formatAmount,
  ORDER_STATUS_LABEL,
  ORDER_TONE,
  parseFixed,
  parseQty,
  scaleQty,
  trimZeros,
  useMfg,
  useMfgCall,
  type BomOption,
  type OrderOptions,
  type OrderResponse,
  type OrdersResponse,
  type OrderStatus,
} from "@/lib/manufacturing";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState, FormDialog, Select, Table, TD, TH, THead, TR, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { formYearDates } from "@/lib/fiscal-year";
import { BranchFilter, fieldErrors, formatDate, formError, Loaded, MfgPage, Pager, Segmented, useDebounced, useDefaultBranch, useSeesCost } from "./shared";
import { LinesEditor, linesCost, newKey, type EditLine } from "./lines-editor";
import { OutputsEditor, outputsValue, type EditOutput } from "./outputs-editor";
import { ListDateFilter } from "@/components/documents/list-dates";
import { resolveListDates } from "@/lib/list-dates";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";
import { RequestIdentityAlert } from "@/components/documents/request-identity-alert";

export function OrdersView() {
  const { href } = useCompany();
  const cost = useSeesCost();
  const [status, setStatus] = useState<"" | OrderStatus>("");
  const [branch, setBranch] = useState("");
  const [search, setSearch] = useState("");
  const [range, setRange] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState("25");
  const q = useDebounced(search.trim(), 250);
  const dates = resolveListDates({ range, from, to });
  const list = useMfg<OrdersResponse>(`production?${new URLSearchParams({ status, branch, q, from: dates.from, to: dates.to, page: String(page), pageSize })}`, { keepPrevious: true });
  const [creating, setCreating] = useState(false);
  const counts = list.data?.counts ?? {};
  const all = (counts.draft ?? 0) + (counts.completed ?? 0) + (counts.cancelled ?? 0);

  return (
    <MfgPage
      resource="manufacturing.production_order"
      title="Production orders"
      description={cost ? "Each order makes a product at a branch. Completing it takes the components out of stock at cost and adds the finished goods at the cost of the components plus the overhead." : "Each order makes a product at a branch. Completing it takes the components out of stock and adds the finished goods."}
      actions={
        list.data?.can.create && (
          <Button onClick={() => setCreating(true)}>
            <Plus />
            New production order
          </Button>
        )
      }
    >
      <Card className="overflow-hidden">
        <div className="flex flex-wrap items-center gap-2 border-b p-4">
          <div className="relative min-w-56 flex-1">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              aria-label="Search"
              className="h-9 pl-8"
              placeholder="Search by number, product or reference"
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setPage(1);
              }}
            />
          </div>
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
          <BranchFilter
            branches={list.data?.branches}
            value={branch}
            onChange={(v) => {
              setBranch(v);
              setPage(1);
            }}
          />
          <Segmented
            label="Status"
            value={status}
            onChange={(v) => {
              setStatus(v);
              setPage(1);
            }}
            options={[
              { value: "", label: `All ${all}` },
              { value: "draft", label: `Draft ${counts.draft ?? 0}` },
              { value: "completed", label: `Completed ${counts.completed ?? 0}` },
              { value: "cancelled", label: `Cancelled ${counts.cancelled ?? 0}` },
            ]}
          />
        </div>
        <Loaded query={list} rows={6}>
          {(data) =>
            data.orders.length === 0 ? (
              <EmptyState icon={<Factory />} title="No production orders here yet">
                {data.can.create && "Start one from a bill of materials when a batch goes on the floor."}
              </EmptyState>
            ) : (
              <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                <Table>
                  <THead>
                    <tr>
                      <TH>Order</TH>
                      <TH>Date</TH>
                      <TH>Product</TH>
                      <TH className="text-right">Quantity</TH>
                      <TH>Branch</TH>
                      {cost && <TH className="text-right">Cost</TH>}
                      <TH>Status</TH>
                    </tr>
                  </THead>
                  <tbody>
                    {data.orders.map((o) => (
                      <TR key={o.id}>
                        <TD>
                          <Link href={href(`manufacturing/production/${o.id}`)} className="font-medium text-primary hover:underline">
                            {o.number ?? "Draft"}
                          </Link>
                          {o.reference && <div className="text-[0.75rem] text-muted-foreground">{o.reference}</div>}
                        </TD>
                        <TD className="whitespace-nowrap">{formatDate(o.date)}</TD>
                        <TD>
                          {o.item.name}
                          <div className="text-[0.75rem] text-muted-foreground">{o.bomCode ?? o.item.code}</div>
                        </TD>
                        <TD className="text-right tabular-nums">
                          {trimZeros(o.qty)} {o.item.unit}
                        </TD>
                        <TD>{o.branch}</TD>
                        {cost && <TD className="text-right tabular-nums">{o.status === "draft" ? "—" : formatAmount(o.totalCost)}</TD>}
                        <TD>
                          <Badge tone={ORDER_TONE[o.status]}>{ORDER_STATUS_LABEL[o.status]}</Badge>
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
      {creating && <OrderDialog onClose={() => setCreating(false)} />}
    </MfgPage>
  );
}

/** Lines of a BOM scaled to a quantity made. */
function scaled(bom: BomOption, qty: string): EditLine[] {
  const made = parseQty(qty);
  return bom.lines.map((l) => ({ key: newKey(), item: l.item, qty: made ? scaleQty(l.qty, made, bom.outputQty) : l.qty, note: l.note }));
}

function scaledOverhead(bom: BomOption, qty: string): string {
  const made = parseQty(qty), batch = parseQty(bom.outputQty), oh = parseFixed(bom.overhead, 2);
  if (!made || !batch || oh === null) return trimZeros(bom.overhead);
  const v = (oh * made * BigInt(2) + batch) / (batch * BigInt(2)); // rounded half up
  const s = v.toString().padStart(3, "0");
  return trimZeros(`${s.slice(0, -2)}.${s.slice(-2)}`);
}

/** New production order, or changes to a draft. Components follow the BOM and quantity until edited by hand. */
export function OrderDialog({ data, onClose }: { data?: OrderResponse; onClose: () => void }) {
  const router = useRouter();
  const { href } = useCompany();
  const opts = useMfg<OrderOptions>("production/options");
  if (!opts.data) {
    return (
      <FormDialog open onOpenChange={(o) => !o && onClose()} title="Production order" footer={<Button variant="ghost" onClick={onClose}>Close</Button>}>
        {opts.error ? <Alert tone="error">{formError(opts.error, [])}</Alert> : <p className="text-sm text-muted-foreground">Loading…</p>}
      </FormDialog>
    );
  }
  return <OrderForm options={opts.data} data={data} onClose={onClose} onCreated={(id) => router.push(href(`manufacturing/production/${id}`))} />;
}

function OrderForm({ options, data, onClose, onCreated }: { options: OrderOptions; data?: OrderResponse; onClose: () => void; onCreated: (id: string) => void }) {
  const o = data?.order;
  const cost = useSeesCost();
  const { company, companyId } = useCompany();
  const { call, refresh } = useMfgCall();
  const defaultBranch = useDefaultBranch(options.branches);
  const [branchId, setBranchId] = useState(o?.branchId ?? defaultBranch);
  const [bomId, setBomId] = useState(o?.bomId ?? options.boms[0]?.id ?? "");
  const bom = options.boms.find((b) => b.id === bomId);
  const [qty, setQty] = useState(o?.qty ?? bom?.outputQty ?? "1");
  const yearDates = formYearDates(companyId, options.today, company.fiscalYearStart);
  const [date, setDate] = useState(o?.date ?? yearDates.max);
  const [reference, setReference] = useState(o?.reference ?? "");
  const [notes, setNotes] = useState(o?.notes ?? "");
  const [overhead, setOverhead] = useState(o ? trimZeros(o.overhead) : bom ? scaledOverhead(bom, bom.outputQty) : "");
  const [lines, setLinesRaw] = useState<EditLine[]>(() =>
    data ? data.lines.map((l) => ({ key: newKey(), item: l.item, qty: l.qty, note: l.note })) : bom ? scaled(bom, bom.outputQty) : [],
  );
  const [outputs, setOutputs] = useState<EditOutput[]>(() =>
    data ? data.outputs.map((x) => ({ key: newKey(), item: x.item, qty: x.qty, rate: x.rate, note: x.note })) : [],
  );
  const [touched, setTouched] = useState(!!data);
  const [ohTouched, setOhTouched] = useState(!!data);
  const identity = useRequestIdentity();
  const setLines = (f: (ls: EditLine[]) => EditLine[]) => {
    setTouched(true);
    setLinesRaw(f);
  };
  const follow = (b: BomOption | undefined, q: string) => {
    if (!b) return;
    if (!touched) setLinesRaw(scaled(b, q));
    if (!ohTouched) setOverhead(scaledOverhead(b, q));
  };
  const save = useMutation({
    mutationFn: () => {
      const body = {
        version: o?.version ?? 0, branchId, bomId, qty, date, reference, notes, overhead: cost ? overhead : undefined,
        lines: lines.map((l) => ({ itemId: l.item.id, qty: l.qty, note: l.note })),
        outputs: outputs.map((x) => ({ itemId: x.item.id, qty: x.qty, rate: cost ? x.rate || "0" : "0", note: x.note })),
      };
      if (!o) assertRequestIdentity(true, identity.key);
      return o ? call(`production/${o.id}`, "PUT", body) : call<{ id: string }>("production", "POST", body, { "Idempotency-Key": identity.key });
    },
    onSuccess: (res) => {
      toast.success(o ? "Production order saved." : "Draft production order made.");
      refresh();
      if (o) onClose();
      else onCreated((res as { id: string }).id);
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["branchId", "bomId", "qty", "date", "reference", "notes", "overhead", "lines", ...lines.flatMap((_, i) => [`lines.${i}.itemId`, `lines.${i}.qty`, `lines.${i}.note`]),
    "outputs", ...outputs.flatMap((_, i) => [`outputs.${i}.itemId`, `outputs.${i}.qty`, `outputs.${i}.rate`, `outputs.${i}.note`])]);
  const material = linesCost(lines);
  const oh = parseFixed(overhead || "0", 2) ?? BigInt(0);
  const byproducts = outputsValue(outputs);
  const made = bom?.item.id ?? o?.item.id;
  const notOutputs = new Set([...(made ? [made] : []), ...lines.map((l) => l.item.id)]);

  return (
    <FormDialog
      open
      onOpenChange={(v) => !v && onClose()}
      className="max-w-4xl"
      title={o ? "Edit production order" : "New production order"}
      description="Components start from the BOM for the quantity you make. Change them to what was really used before completing the order."
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="po-form" type="submit" loading={save.isPending} disabled={(options.boms.length === 0 && !o) || !branchId || (!o && !identity.ready)}>
            {o ? "Save" : "Make draft"}
          </Button>
        </>
      }
    >
      {options.boms.length === 0 && !o ? (
        <Alert tone="info" title="No active bill of materials">
          Add a bill of materials for the product first, under Manufacturing, Bills of materials.
        </Alert>
      ) : (
        <form
          id="po-form"
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate();
          }}
        >
          {!o && <RequestIdentityAlert error={identity.error} onRetry={identity.retry} />}
          {general && <Alert tone="error">{general}</Alert>}
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Bill of materials" htmlFor="po-bom" error={errors.bomId}>
              <Select
                id="po-bom"
                value={bomId}
                onChange={(e) => {
                  setBomId(e.target.value);
                  const b = options.boms.find((x) => x.id === e.target.value);
                  if (b) {
                    setLinesRaw(scaled(b, qty));
                    setTouched(false);
                    setOverhead(scaledOverhead(b, qty));
                    setOhTouched(false);
                  }
                }}
              >
                {o?.bomId && !bom && <option value={o.bomId}>{o.bomCode} (inactive)</option>}
                {options.boms.map((b) => (
                  <option key={b.id} value={b.id}>
                    {b.code} · {b.item.name}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="Branch" htmlFor="po-branch" error={errors.branchId}>
              <Select id="po-branch" value={branchId} onChange={(e) => setBranchId(e.target.value)}>
                {!branchId && <option value="">Choose a branch</option>}
                {options.branches.map((b) => (
                  <option key={b.id} value={b.id}>
                    {b.name}
                  </option>
                ))}
              </Select>
            </Field>
          </div>
          <div className="grid gap-4 sm:grid-cols-4">
            <Field label={`Quantity made${bom ? ` (${bom.item.unit})` : ""}`} htmlFor="po-qty" error={errors.qty} hint={bom ? `One batch makes ${bom.outputQty}.` : undefined}>
              <Input
                id="po-qty"
                inputMode="decimal"
                required
                className="text-right tabular-nums"
                value={qty}
                onChange={(e) => {
                  setQty(e.target.value);
                  follow(bom, e.target.value);
                }}
              />
            </Field>
            <Field label="Date" htmlFor="po-date" error={errors.date}>
              <Input id="po-date" type="date" required min={yearDates.min} max={yearDates.max} value={date} onChange={(e) => setDate(e.target.value)} />
            </Field>
            {cost && (
              <Field label="Overhead" htmlFor="po-overhead" error={errors.overhead} hint="Added to the cost.">
                <Input
                  id="po-overhead"
                  inputMode="decimal"
                  className="text-right tabular-nums"
                  placeholder="0"
                  value={overhead}
                  onChange={(e) => {
                    setOverhead(e.target.value);
                    setOhTouched(true);
                  }}
                />
              </Field>
            )}
            <Field label="Reference" htmlFor="po-ref" error={errors.reference}>
              <Input id="po-ref" maxLength={60} placeholder="Job card no." value={reference} onChange={(e) => setReference(e.target.value)} />
            </Field>
          </div>
          <div className="flex items-center justify-between gap-2">
            <h3 className="text-sm font-semibold">Components used</h3>
            {touched && bom && (
              <Button
                variant="link"
                size="sm"
                type="button"
                onClick={() => {
                  setLinesRaw(scaled(bom, qty));
                  setTouched(false);
                }}
              >
                Reset to BOM
              </Button>
            )}
          </div>
          <LinesEditor id="po-add-line" lines={lines} setLines={setLines} errors={errors} lookupPath={(q) => `production/items?q=${encodeURIComponent(q)}`} exclude={bom?.item.id ?? o?.item.id} />
          <div>
            <h3 className="text-sm font-semibold">By-products and scrap</h3>
            <p className="mb-2 text-[0.8125rem] text-muted-foreground">
              Optional. Off-cuts, scrap or a second grade that also comes out. They come into stock at the rate you give, and that value comes off the cost of the finished goods.
            </p>
            <OutputsEditor id="po-add-output" outputs={outputs} setOutputs={setOutputs} errors={errors} lookupPath={(q) => `production/items?q=${encodeURIComponent(q)}`} exclude={notOutputs} />
          </div>
          {cost && (
            <p className="text-[0.8125rem] text-muted-foreground">
              Estimated cost today: materials {formatAmount(material)} + overhead {formatAmount(oh)}
              {byproducts > BigInt(0) && <> − by-products {formatAmount(byproducts)}</>} ={" "}
              <span className="font-medium text-foreground">{formatAmount(material + oh - byproducts)}</span>. The real cost is taken from stock when the order is completed.
            </p>
          )}
          <Field label="Notes" htmlFor="po-notes" error={errors.notes}>
            <Textarea id="po-notes" rows={2} maxLength={1000} value={notes} onChange={(e) => setNotes(e.target.value)} />
          </Field>
        </form>
      )}
    </FormDialog>
  );
}
