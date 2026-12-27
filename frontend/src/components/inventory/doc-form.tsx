"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ArrowRight, Boxes, PackageSearch, Plus, RotateCw, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { StockPicker } from "@/components/stockpick/stock-picker";
import { api, ApiError, errorMessage } from "@/lib/api";
import { can } from "@/lib/permissions";
import {
  DOC_KIND,
  formatAmount,
  formatFixed,
  formatQty,
  parseFixed,
  parseQty,
  qtyText,
  rupees,
  stateName,
  useInventory,
  useInventoryCall,
  type DocItemOption,
  type Reason,
  type StockDoc,
  type StockDocKind,
  type StockDocOptions,
} from "@/lib/inventory";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Select, Textarea } from "@/components/ui/controls";
import { Alert, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { useTrackedChanges } from "@/lib/unsaved";
import { refusedText, startBranch, useBranchGuard, useKeepOpen, withOwnBranch } from "@/lib/form-context";
import { usesGST } from "@/lib/documents";
import { formYearDates } from "@/lib/fiscal-year";
import { KeepOpen } from "@/components/documents/shared";
import { RequestIdentityAlert } from "@/components/documents/request-identity-alert";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";
import { PageHeader } from "@/components/shell/page-header";
import { fieldErrors, formError, InventoryPage, Loaded, Lookup, Segmented, useSeesCost } from "./shared";

/** New adjustment or transfer, or a draft to edit. */
export function StockDocFormView({ kind, docId }: { kind: StockDocKind; docId?: string }) {
  const k = DOC_KIND[kind];
  const { perms, href } = useCompany();
  // The form keeps its own branch, so nothing here follows the working branch: changing it in the
  // top bar never reloads, unmounts or replaces an open entry (docs/OPERATIONAL_VIEWS.md).
  const doc = useInventory<StockDoc>(`${kind}s/${docId}`, { enabled: !!docId, anyBranch: true });
  const canStart = useKeepOpen(docId ? true : can(perms, k.resource, "CREATE"));
  const options = useInventory<StockDocOptions>(`${kind}s/options`, { enabled: canStart, anyBranch: true });
  const title = docId ? `Edit draft ${k.noun}` : `New stock ${k.noun}`;

  return (
    <InventoryPage resource={k.resource} title={title} bare entry>
      <PageHeader
        title={title}
        crumbs={[
          { label: "Inventory" },
          { label: k.title, href: href(k.path) },
          ...(docId ? [{ label: "Draft", href: href(`${k.path}/${docId}`) }, { label: "Edit" }] : [{ label: "New" }]),
        ]}
      />
      {!canStart ? (
        <Alert tone="error" title={`You cannot make ${k.noun}s here`}>
          Your roles do not include creating stock {k.noun}s at any branch of this company.
        </Alert>
      ) : docId ? (
        <Loaded query={doc} rows={8}>
          {(d) => (
            <KeepOpen
              open={d.can.edit}
              closed={
                <Alert tone="error" title={`This ${k.noun} cannot be edited`}>
                  {d.status === "draft" ? `Your roles do not include editing ${k.noun}s at ${d.branch.name}.` : "Only drafts can be edited."}{" "}
                  <Link href={href(`${k.path}/${d.id}`)} className="text-primary hover:underline">
                    Open it
                  </Link>
                </Alert>
              }
            >
              <Loaded query={options} rows={8}>
                {(o) => <DocForm key={d.version} kind={kind} options={o} doc={d} onReload={() => doc.refetch()} />}
              </Loaded>
            </KeepOpen>
          )}
        </Loaded>
      ) : (
        <Loaded query={options} rows={8}>
          {(o) => <DocForm kind={kind} options={o} />}
        </Loaded>
      )}
    </InventoryPage>
  );
}

type Direction = "in" | "out";

type LineDraft = {
  key: string;
  itemId: string;
  code: string;
  name: string;
  unit: string;
  /** Stock at the (sending) branch, or null while unknown. */
  onHand: string | null;
  direction: Direction;
  quantity: string;
  rate: string;
  note: string;
  manufacturerId?: string | null;
  packId?: string | null;
};

let lineSeq = 0;
const newKey = () => `l${++lineSeq}`;

const FORM_FIELDS = ["branchId", "toBranchId", "date", "reason", "reference", "notes", "lines"];

/** round(qty × rate / 1000), in paise; halves away from zero, as the server does. */
function lineValue(qty: bigint, rate: bigint) {
  const n = qty * rate;
  const neg = n < BigInt(0);
  const a = neg ? -n : n;
  const v = (a + BigInt(500)) / BigInt(1000);
  return neg ? -v : v;
}

function DocForm({ kind, options, doc, onReload }: { kind: StockDocKind; options: StockDocOptions; doc?: StockDoc; onReload?: () => void }) {
  const k = DOC_KIND[kind];
  const transfer = kind === "transfer";
  const { perms, branchId: workingBranch, pending, company, companyId, href } = useCompany();
  // Without the right to see costs there are no rates or values: the server values lines at the purchase price.
  const cost = useSeesCost();
  const router = useRouter();
  const { call, refresh } = useInventoryCall({ anyBranch: true });
  const allowed = options.branches.filter((b) => (doc ? b.canEdit : b.canCreate));
  // Never moves to another branch by itself (docs/OPERATIONAL_VIEWS.md, context resolution).
  const [start] = useState(() => (doc ? { branchId: doc.branch.id, refused: false } : startBranch(allowed, workingBranch, pending)));
  const [branchId, setBranchId] = useState(start.branchId);
  // The entry's own branch stays listed when the user may no longer use it, with the reason.
  const branches = withOwnBranch(allowed, options.branches, branchId, company);
  const branchGuard = useBranchGuard(k.resource, branchId, !!doc, options.branches, true);
  const [toBranchId, setToBranchId] = useState(doc?.toBranch?.id ?? "");
  const yearDates = formYearDates(companyId, options.today, company.fiscalYearStart);
  const [date, setDate] = useState(doc?.date ?? yearDates.max);
  const [reason, setReason] = useState<Reason | "">(doc?.reason ?? (transfer ? "" : "count"));
  const [reference, setReference] = useState(doc?.reference ?? "");
  const [notes, setNotes] = useState(doc?.notes ?? "");
  const [lines, setLines] = useState<LineDraft[]>(() =>
    (doc?.lines ?? []).map((l) => {
      const out = l.quantity.startsWith("-");
      return {
        key: newKey(), itemId: l.itemId, code: l.code, name: l.name, unit: l.unit, onHand: l.onHand,
        direction: out ? "out" : "in", quantity: formatQty(out ? l.quantity.slice(1) : l.quantity).replaceAll(",", ""), rate: l.rate, note: l.note,
        manufacturerId: l.manufacturerId ?? null, packId: l.packId ?? null,
      };
    }),
  );
  const identity = useRequestIdentity();
  /** The line just added, whose quantity box takes the focus as it appears. */
  const [focusKey, setFocusKey] = useState<string | null>(null);

  const from = options.branches.find((b) => b.id === branchId);
  const to = options.toBranches?.find((b) => b.id === toBranchId);
  const otherState = transfer && !!from && !!to && from.stateCode !== to.stateCode;
  const gstSupply = otherState && usesGST(date);
  /** A branch in the transfer has no GSTIN for its state, which a GST tax invoice to another state needs. */
  const missingGstin = gstSupply ? [from, to].find((b) => !b.hasGstin) : undefined;
  const canApprove = !!branchId && can(perms, k.resource, "APPROVE", branchId);
  const opening = reason === "opening";

  const setLine = (key: string, patch: Partial<LineDraft>) => setLines((ls) => ls.map((l) => (l.key === key ? { ...l, ...patch } : l)));
  const [picking, setPicking] = useState(false);
  /** Removes stock: an adjustment line marked Remove (opening stock only adds). */
  const removes = (l: LineDraft) => !transfer && !opening && l.direction === "out";
  const signed = (l: LineDraft) => {
    const q = parseQty(l.quantity);
    if (q === null) return null;
    return removes(l) ? -q : q;
  };
  const values = lines.map((l) => {
    const q = signed(l), r = parseFixed(l.rate, 2);
    return q === null || r === null ? null : lineValue(q, r);
  });
  const total = values.reduce<bigint>((a, v) => a + (v ?? BigInt(0)), BigInt(0));

  /** Stock at a newly chosen branch, for the items already on the lines. */
  const refreshStock = async (branch: string) => {
    setLines((ls) => ls.map((l) => ({ ...l, onHand: null })));
    const found = await Promise.all(
      lines.map((l) =>
        api<{ items: DocItemOption[] }>(`/c/${companyId}/inventory/${kind}s/items?q=${encodeURIComponent(l.code)}&branch=${branch}`, {
          branchId: null, // the stock at the entry's own branch (the query names it), not the working one
        })
          .then((r) => [l.itemId, r.items.find((it) => it.id === l.itemId)?.onHand ?? null] as const)
          .catch(() => [l.itemId, null] as const),
      ),
    );
    const map = new Map(found);
    setLines((ls) => ls.map((l) => ({ ...l, onHand: map.get(l.itemId) ?? null })));
  };

  // What would be saved: sent on save, and compared to find unsaved work.
  const body = {
    branchId: branchId || null,
    toBranchId: transfer ? toBranchId || null : null,
    date,
    reason: transfer ? "" : reason,
    reference,
    notes,
    version: doc?.version ?? 0,
    lines: lines.map((l) => ({
      itemId: l.itemId,
      quantity: removes(l) ? `-${l.quantity.trim()}` : l.quantity,
      rate: transfer ? "" : l.rate,
      note: l.note,
      manufacturerId: l.manufacturerId ?? null,
      packId: l.packId ?? null,
    })),
  };

  const save = useMutation({
    mutationFn: async (approve: boolean) => {
      assertRequestIdentity(!doc, identity.key);
      const { id } = doc
        ? await call<{ id: string }>(`${kind}s/${doc.id}`, "PUT", body)
        : await call<{ id: string }>(`${kind}s`, "POST", body, { "Idempotency-Key": identity.key });
      if (!approve) return { id, number: null, approveError: null };
      try {
        const { number } = await call<{ number: string }>(`${kind}s/${id}/approve`, "POST");
        return { id, number, approveError: null };
      } catch (e) {
        return { id, number: null, approveError: e };
      }
    },
    onSuccess: ({ id, number, approveError }) => {
      refresh();
      if (approveError) toast.error(`Saved as a draft, but not approved: ${errorMessage(approveError)}`);
      else toast.success(number ? `${transfer ? "Transfer" : "Adjustment"} ${number} approved.` : "Draft saved.");
      router.push(href(`${k.path}/${id}`));
    },
  });

  const errors = fieldErrors(save.error);
  const general = formError(save.error, [...FORM_FIELDS, ...Object.keys(errors).filter((key) => key.startsWith("lines."))]);
  const stale = save.error instanceof ApiError && save.error.code === "stale";
  const lineError = (i: number, f: string) => errors[`lines.${i}.${f}`];

  // Unsaved work is kept when the working context changes, and asked about before leaving.
  const guard = useTrackedChanges(body, save.isSuccess);
  // Nothing is sent while the branch still has to be chosen, or may no longer be used.
  const submit = (approve: boolean) => {
    if (!doc && !identity.ready) return;
    if (!branchGuard.blocked && !save.isPending) save.mutate(approve);
  };

  return (
    <form
      {...guard.formProps}
      className="space-y-6 pb-4"
      onSubmit={(e) => {
        e.preventDefault();
        submit(false);
      }}
      onKeyDown={(e) => {
        if (e.key === "Enter" && (e.target as HTMLElement).tagName === "INPUT") e.preventDefault();
      }}
    >
      {!doc && <RequestIdentityAlert error={identity.error} onRetry={identity.retry} />}
      {stale ? (
        <Alert tone="error" title={`Someone else saved this ${k.noun} after you opened it`}>
          <p>Reload it to see their changes; what you typed here will be lost.</p>
          <Button type="button" variant="outline" size="sm" className="mt-2" onClick={onReload}>
            <RotateCw />
            Reload
          </Button>
        </Alert>
      ) : (
        general && <Alert tone="error">{general}</Alert>
      )}
      {branchGuard.revokedText && (
        <Alert tone="error" title="This entry cannot be saved here now">
          {branchGuard.revokedText}
        </Alert>
      )}

      <Card>
        <CardHeader
          title={transfer ? "Where the goods go" : "What changes"}
          description={
            transfer
              ? "Within a state the goods go on a delivery challan. From 1 July 2017, goods to a branch in another state go on a tax invoice with integrated tax at each item's GST rate, which needs the GSTIN of both branches. Before that day an interstate transfer is a stock movement with no tax invoice."
              : "Lines that add stock raise the branch's stock; lines that remove it lower it, on approval."
          }
        />
        <CardBody className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
          <Field label={transfer ? "From branch" : "Branch"} htmlFor="sd-branch" error={errors.branchId} hint={refusedText(start.refused && !branchId, company, workingBranch)}>
            <Select
              id="sd-branch"
              required
              value={branchId}
              aria-invalid={!!errors.branchId}
              onChange={(e) => {
                setBranchId(e.target.value);
                if (e.target.value === toBranchId) setToBranchId("");
                if (lines.length) void refreshStock(e.target.value);
              }}
            >
              {branches.length === 0 && <option value="">No branch available</option>}
              {branches.length > 0 && !branchId && <option value="">Choose a branch</option>}
              {branches.map((b) => (
                <option key={b.id} value={b.id}>
                  {b.name}
                </option>
              ))}
            </Select>
          </Field>
          {transfer ? (
            <Field
              label="To branch"
              htmlFor="sd-to"
              error={
                errors.toBranchId ??
                (missingGstin
                  ? `Set the ${stateName(missingGstin.stateCode)} GSTIN of ${missingGstin.name} in Administration › Branches first: goods sent to another state go on a tax invoice.`
                  : undefined)
              }
              hint={
                gstSupply && !missingGstin
                  ? `${to?.name} is in ${stateName(to?.stateCode ?? "")}: on approval this becomes a tax invoice with IGST, which ${to?.name} takes as input credit when it receives the goods.`
                  : otherState && !usesGST(date)
                    ? `${to?.name} is in ${stateName(to?.stateCode ?? "")}: before 1 July 2017 this is a stock transfer with no tax invoice.`
                    : undefined
              }
            >
              <Select id="sd-to" required value={toBranchId} aria-invalid={!!errors.toBranchId || !!missingGstin} onChange={(e) => setToBranchId(e.target.value)}>
                <option value="" disabled>
                  Choose…
                </option>
                {options.toBranches
                  ?.filter((b) => b.id !== branchId)
                  .map((b) => (
                    <option key={b.id} value={b.id}>
                      {b.name}
                      {from && b.stateCode !== from.stateCode ? ` (${stateName(b.stateCode)})` : ""}
                    </option>
                  ))}
              </Select>
            </Field>
          ) : (
            <Field label="Reason" htmlFor="sd-reason" error={errors.reason}>
              <Select id="sd-reason" required value={reason} aria-invalid={!!errors.reason} onChange={(e) => setReason(e.target.value as Reason)}>
                {options.reasons?.map((r) => (
                  <option key={r.value} value={r.value}>
                    {r.label}
                  </option>
                ))}
              </Select>
            </Field>
          )}
          <Field label="Date" htmlFor="sd-date" error={errors.date} hint={transfer ? "When the goods leave." : "When the stock changed."}>
            <Input id="sd-date" type="date" required min={yearDates.min} max={yearDates.max} value={date} aria-invalid={!!errors.date} onChange={(e) => setDate(e.target.value)} />
          </Field>
          <Field label="Reference" htmlFor="sd-ref" error={errors.reference} hint={transfer ? "Indent or vehicle number." : "Count sheet or report number."}>
            <Input id="sd-ref" maxLength={40} value={reference} aria-invalid={!!errors.reference} onChange={(e) => setReference(e.target.value)} />
          </Field>
        </CardBody>
      </Card>

      <Card className="overflow-visible">
        <CardHeader
          title="Items"
          description={
            transfer
              ? `Goods only, carried at purchase price. Stock shown is at ${from?.name ?? "the sending branch"}.`
              : cost
                ? `Goods only. Stock shown is at ${from?.name ?? "the branch"}; the rate values the change, and defaults to the purchase price.`
                : `Goods only. Stock shown is at ${from?.name ?? "the branch"}.`
          }
          action={
            transfer ? (
              <Button type="button" variant="outline" size="sm" disabled={!branchId} onClick={() => setPicking(true)}>
                <Boxes />
                Pick from stock
              </Button>
            ) : undefined
          }
        />
        {errors.lines && <p className="px-5 pt-2 text-[0.8125rem] text-destructive">{errors.lines}</p>}
        {picking && branchId && (
          <StockPicker
            branchId={branchId}
            asOf={date}
            purpose="transfer"
            onClose={() => setPicking(false)}
            onPick={(p) => {
              // Duet D2.5: a transfer takes only stock that is there (Cursor's product-stock read).
              setLines((ls) => [
                ...ls.filter((l) => l.itemId),
                { key: newKey(), itemId: p.row.itemId, code: p.row.itemCode, name: p.row.itemName, unit: p.row.unit, onHand: p.row.quantity, direction: "out", quantity: p.quantity, rate: "", note: p.note,
                  manufacturerId: p.manufacturerId, packId: p.packId },
              ]);
              setPicking(false);
            }}
          />
        )}
        <div className="overflow-x-auto px-2 pb-2 pt-3">
          <table className="w-full min-w-[52rem] text-sm">
            <thead className="text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="w-8 px-2 py-2 font-medium">#</th>
                <th className="px-2 py-2 font-medium">Item</th>
                <th className="w-28 px-2 py-2 text-right font-medium">In stock</th>
                {!transfer && <th className="w-40 px-2 py-2 font-medium">Change</th>}
                <th className="w-28 px-2 py-2 text-right font-medium">Qty</th>
                <th className="w-28 px-2 py-2 text-right font-medium">{transfer ? "After sending" : "After"}</th>
                {cost && <th className="w-28 px-2 py-2 text-right font-medium">Rate</th>}
                {cost && <th className="w-32 px-2 py-2 text-right font-medium">Value</th>}
                <th className="w-10 px-1 py-2">
                  <span className="sr-only">Remove</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {lines.map((l, i) => {
                const cell = "h-9 px-2 text-[0.8125rem]";
                const q = signed(l);
                const have = l.onHand === null ? null : parseFixed(l.onHand.replace("-", ""), 3);
                const haveSigned = have === null ? null : l.onHand?.startsWith("-") ? -have : have;
                const after = haveSigned === null || q === null ? null : transfer ? haveSigned - q : haveSigned + q;
                const short = after !== null && after < BigInt(0);
                return (
                  <tr key={l.key} className="border-t align-top">
                    <td className="px-2 py-2.5 text-muted-foreground tabular-nums">{i + 1}</td>
                    <td className="px-2 py-1.5">
                      <div className="pt-1 font-medium">{l.name}</div>
                      <div className="text-[0.75rem] text-muted-foreground">
                        <code>{l.code}</code> · per {l.unit}
                      </div>
                      <Input
                        aria-label={`Line ${i + 1} note`}
                        className="mt-1.5 h-8 px-2 text-[0.8125rem]"
                        placeholder="Note (optional)"
                        maxLength={120}
                        value={l.note}
                        aria-invalid={!!lineError(i, "note")}
                        onChange={(e) => setLine(l.key, { note: e.target.value })}
                      />
                      <CellError text={lineError(i, "itemId") ?? lineError(i, "note")} />
                    </td>
                    <td className="px-2 py-2.5 text-right tabular-nums text-muted-foreground">
                      {l.onHand === null ? "…" : formatQty(l.onHand)}
                    </td>
                    {!transfer && (
                      <td className="px-2 py-1.5">
                        <Segmented<Direction>
                          label={`Line ${i + 1} change`}
                          value={opening ? "in" : l.direction}
                          onChange={(v) => !opening && setLine(l.key, { direction: v })}
                          className={cn(opening && "opacity-60")}
                          options={[
                            { value: "in", label: "Add" },
                            { value: "out", label: "Remove" },
                          ]}
                        />
                      </td>
                    )}
                    <td className="px-2 py-1.5">
                      <Input
                        aria-label={`Line ${i + 1} quantity`}
                        className={cn(cell, "text-right tabular-nums")}
                        inputMode="decimal"
                        autoFocus={l.key === focusKey}
                        value={l.quantity}
                        aria-invalid={!!lineError(i, "quantity") || (l.quantity !== "" && parseQty(l.quantity) === null)}
                        onChange={(e) => setLine(l.key, { quantity: e.target.value.replace(/[^\d.]/g, "") })}
                      />
                      <CellError text={lineError(i, "quantity")} />
                    </td>
                    <td className={cn("px-2 py-2.5 text-right tabular-nums", short && "font-medium text-destructive")}>
                      {after === null ? "—" : formatQty(qtyText(after))}
                      {short && <div className="text-[0.6875rem] font-normal">Not enough stock</div>}
                    </td>
                    {cost && (
                      <td className="px-2 py-1.5">
                        {transfer ? (
                          <div className="py-1.5 text-right tabular-nums text-muted-foreground">{formatAmount(l.rate)}</div>
                        ) : (
                          <Input
                            aria-label={`Line ${i + 1} rate`}
                            className={cn(cell, "text-right tabular-nums")}
                            inputMode="decimal"
                            value={l.rate}
                            aria-invalid={!!lineError(i, "rate") || (l.rate !== "" && parseFixed(l.rate, 2) === null)}
                            onChange={(e) => setLine(l.key, { rate: e.target.value })}
                            onBlur={() => {
                              const v = parseFixed(l.rate, 2);
                              if (v !== null) setLine(l.key, { rate: formatFixed(v, 2) });
                            }}
                          />
                        )}
                        <CellError text={lineError(i, "rate")} />
                      </td>
                    )}
                    {cost && <LineValue value={values[i]} />}
                    <td className="px-1 py-1.5">
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        aria-label={`Remove line ${i + 1}`}
                        onClick={() => setLines((ls) => ls.filter((x) => x.key !== l.key))}
                      >
                        <Trash2 className="text-muted-foreground" />
                      </Button>
                    </td>
                  </tr>
                );
              })}
              <tr className="border-t">
                <td className="px-2 py-2.5 text-muted-foreground">
                  <Plus className="size-4" />
                </td>
                <td className="px-2 py-1.5" colSpan={transfer ? 3 : 4}>
                  <Lookup<DocItemOption>
                    module="inventory"
                    id="sd-add-item"
                    ariaLabel="Add an item"
                    autoFocus={!doc}
                    className="h-9 text-[0.8125rem]"
                    placeholder={lines.length >= 200 ? "A document can have up to 200 lines" : "Search goods by name, code or HSN to add a line…"}
                    anyBranch
                    path={(q) => `${kind}s/items?q=${encodeURIComponent(q)}&branch=${branchId}`}
                    onPick={(it) => {
                      if (lines.length >= 200) return;
                      const existing = lines.find((l) => l.itemId === it.id);
                      if (existing) {
                        toast.info(`${it.name} is already on line ${lines.indexOf(existing) + 1}.`);
                        return;
                      }
                      const key = newKey();
                      setFocusKey(key);
                      setLines((ls) => [
                        ...ls,
                        {
                          key, itemId: it.id, code: it.code, name: it.name, unit: it.unit, onHand: it.onHand,
                          direction: "in", quantity: "", rate: it.rate, note: "",
                        },
                      ]);
                    }}
                    render={(it) => (
                      <div className="flex items-baseline justify-between gap-3">
                        <div className="min-w-0">
                          <div className="truncate font-medium">{it.name}</div>
                          <div className="text-[0.75rem] text-muted-foreground">
                            {it.code} · HSN {it.hsn} · ₹{formatAmount(it.rate)} per {it.unit}
                          </div>
                        </div>
                        <span className={cn("shrink-0 text-[0.75rem] tabular-nums", it.onHand.startsWith("-") ? "text-destructive" : "text-muted-foreground")}>
                          {formatQty(it.onHand)} {it.unit} here
                        </span>
                      </div>
                    )}
                    empty={
                      <span className="flex items-center gap-2">
                        <PackageSearch className="size-4" />
                        No active goods match.
                      </span>
                    }
                  />
                </td>
                <td colSpan={cost ? 4 : 2} />
              </tr>
            </tbody>
          </table>
        </div>
      </Card>

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
        <Card>
          <CardHeader title="Notes" description={transfer ? "Printed on the delivery challan." : "Why the stock changed, for whoever approves it. Printed on the voucher."} />
          <CardBody>
            <Textarea aria-label="Notes" rows={4} maxLength={1000} value={notes} aria-invalid={!!errors.notes} onChange={(e) => setNotes(e.target.value)} />
            {errors.notes && <p className="mt-1 text-[0.8125rem] text-destructive">{errors.notes}</p>}
          </CardBody>
        </Card>
        <Card>
          <CardBody className="space-y-2 text-sm">
            <div className="flex justify-between">
              <span>Lines</span>
              <span className="tabular-nums">{lines.length}</span>
            </div>
            {cost && (
              <div className="flex items-baseline justify-between border-t pt-3">
                <span className="font-semibold">{transfer ? "Value sent" : "Net value"}</span>
                <span className={cn("text-xl font-semibold tabular-nums", total < BigInt(0) && "text-destructive")}>{rupees(total)}</span>
              </div>
            )}
            {transfer && from && to && (
              <p className="text-[0.75rem] text-muted-foreground">
                {gstSupply ? "IGST at each item's rate is added on approval." : "Delivery challan, no tax."}
              </p>
            )}
            {transfer && from && to && (
              <p className="flex flex-wrap items-center gap-1.5 text-[0.75rem] text-muted-foreground">
                {from.name} <ArrowRight className="size-3" /> {to.name}
              </p>
            )}
            {cost && values.some((v) => v === null) && <p className="text-[0.75rem] text-destructive">Lines without a valid quantity or rate are not counted.</p>}
          </CardBody>
        </Card>
      </div>

      <div className="sticky bottom-4 z-20">
        <Card className="flex flex-wrap items-center justify-end gap-2 px-4 py-3 shadow-lg">
          <span className="mr-auto text-[0.8125rem] text-muted-foreground">
            {doc ? `Draft · saved by ${doc.updatedBy ?? doc.createdBy}` : "Not saved yet"}
            {!canApprove && " · someone who can approve will post it"}
          </span>
          <Link href={href(doc ? `${k.path}/${doc.id}` : k.path)} className={buttonClass("ghost")}>
            Cancel
          </Link>
          <Button type="submit" variant={canApprove ? "outline" : "primary"} disabled={branchGuard.blocked || (!doc && !identity.ready)} loading={save.isPending && save.variables === false}>
            Save draft
          </Button>
          {canApprove && (
            <Button type="button" loading={save.isPending && save.variables === true} disabled={save.isPending || branchGuard.blocked || (!doc && !identity.ready)} onClick={() => submit(true)}>
              Save and approve
            </Button>
          )}
        </Card>
      </div>
    </form>
  );
}

function LineValue({ value }: { value: bigint | null }) {
  return (
    <td className={cn("px-2 py-2.5 text-right font-medium tabular-nums", value !== null && value < BigInt(0) && "text-destructive")}>
      {value === null ? "—" : formatAmount(value)}
    </td>
  );
}

function CellError({ text }: { text?: string }) {
  return text ? <p className="mt-1 text-[0.75rem] leading-tight text-destructive">{text}</p> : null;
}
