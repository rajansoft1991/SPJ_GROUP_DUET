"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ListChecks, Pencil, Plus, Search, Trash2 } from "lucide-react";
import { toast } from "sonner";
import {
  formatAmount,
  mulDiv,
  parseFixed,
  parseQty,
  trimZeros,
  useMfg,
  useMfgCall,
  type Bom,
  type BomResponse,
  type BomsResponse,
  type ItemRef,
} from "@/lib/manufacturing";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Checkbox, ConfirmDialog, EmptyState, FormDialog, Table, TD, TH, THead, TR, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { CODE_LOCKED } from "@/lib/codes";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";
import { fieldErrors, formatDate, formError, Loaded, Lookup, MfgPage, Pager, Segmented, useDebounced, useSeesCost } from "./shared";
import { LinesEditor, linesCost, newKey, type EditLine } from "./lines-editor";
import { ListDateFilter } from "@/components/documents/list-dates";
import { resolveListDates } from "@/lib/list-dates";

export function BomsView() {
  const cost = useSeesCost();
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState<"active" | "inactive" | "all">("active");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState("50");
  const [range, setRange] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const q = useDebounced(search.trim(), 250);
  const dates = resolveListDates({ range, from, to });
  const list = useMfg<BomsResponse>(`boms?${new URLSearchParams({ q, status, page: String(page), pageSize, from: dates.from, to: dates.to })}`, { keepPrevious: true });
  const resetPage = <T,>(set: (v: T) => void) => (v: T) => {
    set(v);
    setPage(1);
  };
  const [editing, setEditing] = useState<string | "new" | null>(null);
  const [deleting, setDeleting] = useState<Bom | null>(null);
  const { call, refresh } = useMfgCall();
  const remove = useMutation({
    mutationFn: (b: Bom) => call(`boms/${b.id}`, "DELETE"),
    onSuccess: () => {
      toast.success("Bill of materials deleted.");
      setDeleting(null);
      refresh();
    },
  });

  return (
    <MfgPage
      resource="manufacturing.bom"
      title="Bills of materials"
      description={cost ? "What goes into one batch of each product you make: the components, their quantities and the overhead per batch. Production orders start from a BOM." : "What goes into one batch of each product you make: the components and their quantities. Production orders start from a BOM."}
      actions={
        list.data?.can.create && (
          <Button onClick={() => setEditing("new")}>
            <Plus />
            New BOM
          </Button>
        )
      }
    >
      <Card className="overflow-hidden">
        <div className="flex flex-wrap items-center gap-2 border-b p-4">
          <div className="relative min-w-56 flex-1">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input aria-label="Search" className="h-9 pl-8" placeholder="Search by code, name or product" value={search} onChange={(e) => resetPage(setSearch)(e.target.value)} />
          </div>
          <Segmented
            label="Status"
            value={status}
            onChange={resetPage(setStatus)}
            options={[
              { value: "active", label: "Active" },
              { value: "inactive", label: "Inactive" },
              { value: "all", label: "All" },
            ]}
          />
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
        <Loaded query={list} rows={5}>
          {(data) =>
            data.boms.length === 0 ? (
              <EmptyState icon={<ListChecks />} title={q || status !== "active" ? "No bills of materials match" : "No bills of materials yet"}>
                {data.can.create && !q && "Add one for each product you make: the item, how many a batch makes, and its components."}
              </EmptyState>
            ) : (
              <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                <Table>
                  <THead>
                    <tr>
                      <TH>BOM</TH>
                      <TH>Makes</TH>
                      <TH className="text-right">Batch</TH>
                      <TH className="text-right">Components</TH>
                      {cost && <TH className="text-right">Overhead per batch</TH>}
                      <TH className="text-right">Orders</TH>
                      <TH className="w-24" />
                    </tr>
                  </THead>
                  <tbody>
                    {data.boms.map((b) => (
                      <TR key={b.id}>
                        <TD>
                          <button type="button" className="text-left font-medium text-primary hover:underline" onClick={() => setEditing(b.id)}>
                            {b.code}
                          </button>
                          <div className="text-[0.75rem] text-muted-foreground">{b.name}</div>
                        </TD>
                        <TD>
                          {b.item.name}
                          <div className="text-[0.75rem] text-muted-foreground">{b.item.code}</div>
                        </TD>
                        <TD className="text-right tabular-nums">
                          {b.outputQty} {b.item.unit}
                        </TD>
                        <TD className="text-right tabular-nums">{b.components}</TD>
                        {cost && <TD className="text-right tabular-nums">{formatAmount(b.overhead)}</TD>}
                        <TD className="text-right tabular-nums">{b.orders}</TD>
                        <TD>
                          <div className="flex justify-end gap-1">
                            {!b.isActive && <Badge tone="outline">Inactive</Badge>}
                            {data.can.edit && (
                              <Button variant="ghost" size="icon-sm" aria-label={`Edit ${b.code}`} onClick={() => setEditing(b.id)}>
                                <Pencil />
                              </Button>
                            )}
                            {data.can.delete && b.orders === 0 && (
                              <Button
                                variant="ghost"
                                size="icon-sm"
                                aria-label={`Delete ${b.code}`}
                                onClick={() => {
                                  remove.reset();
                                  setDeleting(b);
                                }}
                              >
                                <Trash2 />
                              </Button>
                            )}
                          </div>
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
      {editing === "new" && <BomDialog onClose={() => setEditing(null)} />}
      {editing && editing !== "new" && <EditBom id={editing} onClose={() => setEditing(null)} />}
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(o) => !o && setDeleting(null)}
        title={`Delete ${deleting?.code ?? "BOM"}?`}
        confirmLabel="Delete"
        destructive
        loading={remove.isPending}
        onConfirm={() => deleting && remove.mutate(deleting)}
      >
        {remove.error ? <Alert tone="error">{formError(remove.error, [])}</Alert> : "No production order uses it. It moves to the Recycle Bin, where it can be restored."}
      </ConfirmDialog>
    </MfgPage>
  );
}

function EditBom({ id, onClose }: { id: string; onClose: () => void }) {
  const d = useMfg<BomResponse>(`boms/${id}`);
  if (!d.data) {
    return (
      <FormDialog open onOpenChange={(o) => !o && onClose()} title="Bill of materials" footer={<Button variant="ghost" onClick={onClose}>Close</Button>}>
        {d.error ? <Alert tone="error">{formError(d.error, [])}</Alert> : <p className="text-sm text-muted-foreground">Loading…</p>}
      </FormDialog>
    );
  }
  return <BomDialog data={d.data} onClose={onClose} />;
}

export function BomDialog({ data, onClose }: { data?: BomResponse; onClose: () => void }) {
  const b = data?.bom;
  const cost = useSeesCost();
  const readOnly = !!data && !data.can.edit;
  const { call, refresh } = useMfgCall();
  const identity = useRequestIdentity();
  const [code, setCode] = useState(b?.code ?? "");
  const [name, setName] = useState(b?.name ?? "");
  const [item, setItem] = useState<ItemRef | null>(b?.item ?? null);
  const [outputQty, setOutputQty] = useState(b?.outputQty ?? "1");
  const [overhead, setOverhead] = useState(b ? trimZeros(b.overhead) : "");
  const [notes, setNotes] = useState(b?.notes ?? "");
  const [active, setActive] = useState(b?.isActive ?? true);
  const [lines, setLines] = useState<EditLine[]>(() => (data?.lines ?? []).map((l) => ({ key: newKey(), item: l.item, qty: l.qty, note: l.note })));
  const save = useMutation({
    mutationFn: () => {
      const body = {
        code, name, itemId: item?.id ?? "", outputQty, overhead: cost ? overhead : "", notes, isActive: active,
        lines: lines.map((l) => ({ itemId: l.item.id, qty: l.qty, note: l.note })),
      };
      if (!b) assertRequestIdentity(true, identity.key);
      return b ? call(`boms/${b.id}`, "PUT", body) : call<{ code: string }>("boms", "POST", body, { "Idempotency-Key": identity.key });
    },
    onSuccess: (res) => {
      toast.success(b ? "Bill of materials saved." : `Bill of materials ${(res as { code: string }).code} added.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["code", "name", "itemId", "outputQty", "overhead", "notes", "lines", ...lines.flatMap((_, i) => [`lines.${i}.itemId`, `lines.${i}.qty`, `lines.${i}.note`])]);
  const material = linesCost(lines);
  const oh = parseFixed(overhead || "0", 2) ?? BigInt(0);
  const out = parseQty(outputQty);
  const perUnit = out && out > BigInt(0) ? mulDiv(material + oh, BigInt(1000), BigInt(1), out) : null;

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      className="max-w-4xl"
      title={b ? (readOnly ? b.code : `Edit ${b.code}`) : "New bill of materials"}
      description={b ? `Added by ${b.createdBy} on ${formatDate(b.createdAt)}${b.updatedBy ? `, last changed by ${b.updatedBy}` : ""}. Orders already made keep their own components.` : cost ? "List what goes into one batch. Costs below use each item's current average cost." : "List what goes into one batch."}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {readOnly ? "Close" : "Cancel"}
          </Button>
          {!readOnly && (
            <Button form="bom-form" type="submit" loading={save.isPending}>
              {b ? "Save" : "Add BOM"}
            </Button>
          )}
        </>
      }
    >
      <form
        id="bom-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <div className="grid gap-4 sm:grid-cols-[10rem_minmax(0,1fr)]">
          <Field label="Code" htmlFor="bom-code" error={errors.code} hint={b ? CODE_LOCKED : "Blank gives the next BOM number."}>
            <Input
              id="bom-code"
              maxLength={30}
              disabled={readOnly}
              readOnly={!!b}
              aria-readonly={!!b}
              value={code}
              onChange={(e) => !b && setCode(e.target.value.toUpperCase())}
            />
          </Field>
          <Field label="Name" htmlFor="bom-name" error={errors.name}>
            <Input id="bom-name" required maxLength={120} disabled={readOnly} value={name} onChange={(e) => setName(e.target.value)} placeholder="Heavy duty bracket, batch of 10" />
          </Field>
        </div>
        <div className="grid gap-4 sm:grid-cols-[minmax(0,1fr)_10rem_10rem]">
          <Field label="Product made" htmlFor="bom-item" error={errors.itemId}>
            {item ? (
              <div className="flex h-10 items-center justify-between gap-2 rounded-md border bg-muted/30 px-3 text-sm">
                <span className="truncate">
                  <span className="font-medium">{item.name}</span> <span className="text-muted-foreground">{item.code}</span>
                </span>
                {!readOnly && (
                  <Button variant="link" size="sm" type="button" onClick={() => setItem(null)}>
                    Change
                  </Button>
                )}
              </div>
            ) : (
              <Lookup<ItemRef>
                module="manufacturing"
                id="bom-item"
                placeholder="Search goods by name or code…"
                path={(q) => `boms/items?q=${encodeURIComponent(q)}`}
                render={(it) => (
                  <span>
                    <span className="font-medium">{it.name}</span> <span className="text-muted-foreground">{it.code}</span>
                  </span>
                )}
                onPick={(it) => {
                  setItem(it);
                  setLines((ls) => ls.filter((l) => l.item.id !== it.id));
                  if (!name) setName(it.name);
                }}
              />
            )}
          </Field>
          <Field label={`Batch makes${item ? ` (${item.unit})` : ""}`} htmlFor="bom-output" error={errors.outputQty}>
            <Input id="bom-output" inputMode="decimal" required disabled={readOnly} className="text-right tabular-nums" value={outputQty} onChange={(e) => setOutputQty(e.target.value)} />
          </Field>
          {cost && (
            <Field label="Overhead per batch" htmlFor="bom-overhead" error={errors.overhead} hint="Labour, power, machine time.">
              <Input id="bom-overhead" inputMode="decimal" disabled={readOnly} className="text-right tabular-nums" placeholder="0" value={overhead} onChange={(e) => setOverhead(e.target.value)} />
            </Field>
          )}
        </div>
        <LinesEditor id="bom-add-line" lines={lines} setLines={setLines} errors={errors} lookupPath={(q) => `boms/items?q=${encodeURIComponent(q)}`} exclude={item?.id} disabled={readOnly} />
        {cost && (
          <div className="grid gap-2 rounded-lg bg-muted/40 p-3 text-sm sm:grid-cols-3">
            <div>
              <div className="text-[0.75rem] text-muted-foreground">Materials per batch</div>
              <div className="font-medium tabular-nums">{formatAmount(material)}</div>
            </div>
            <div>
              <div className="text-[0.75rem] text-muted-foreground">With overhead</div>
              <div className="font-medium tabular-nums">{formatAmount(material + oh)}</div>
            </div>
            <div>
              <div className="text-[0.75rem] text-muted-foreground">Estimated cost per {item?.unit ?? "unit"}</div>
              <div className="font-semibold tabular-nums">{perUnit === null ? "—" : formatAmount(perUnit)}</div>
            </div>
          </div>
        )}
        <Field label="Notes" htmlFor="bom-notes" error={errors.notes}>
          <Textarea id="bom-notes" rows={2} maxLength={1000} disabled={readOnly} value={notes} onChange={(e) => setNotes(e.target.value)} placeholder="Process steps, quality checks" />
        </Field>
        {b && (
          <label className="flex items-center gap-2 text-sm">
            <Checkbox checked={active} disabled={readOnly} onCheckedChange={(v) => setActive(v === true)} />
            Active: offered for new production orders
          </label>
        )}
      </form>
    </FormDialog>
  );
}
