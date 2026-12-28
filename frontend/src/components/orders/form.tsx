"use client";

import { defaultGST, slabsOn } from "@/lib/tax-rules";
import { TaxHint } from "@/components/documents/tax-hint";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useMemo, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Building2, Plus, RotateCw, Trash2, UserRound } from "lucide-react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import { can } from "@/lib/permissions";
import {
  amountInWords,
  computeLineOn,
  taxLabel,
  taxRateHeading,
  usesGST,
  withTaxHeading,
  computeTotals,
  formatAmount,
  formatFixed,
  ORDER_KINDS,
  orderHref,
  parseFixed,
  trimZeros,
  useOrders,
  useOrdersCall,
  type ItemOption,
  type LineAmounts,
  type Order,
  type OrderKind,
  type OrderKindKey,
  type OrderOptions,
  type Party,
} from "@/lib/orders";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Select, Switch, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { ENTRY_TEXT, useEntryContext, useKeepOpen } from "@/lib/form-context";
import { formYearDates } from "@/lib/fiscal-year";
import { useTrackedChanges } from "@/lib/unsaved";
import { PageHeader } from "@/components/shell/page-header";
import { CustomerDialog } from "@/components/sales/customers";
import { SupplierDialog } from "@/components/purchase/suppliers";
import { KeepOpen } from "@/components/documents/shared";
import { RequestIdentityAlert } from "@/components/documents/request-identity-alert";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";
import { addDays, fieldErrors, formError, Loaded, Lookup, moduleLabel, OrderPage } from "./shared";

/** New quotation or order, or a draft to edit. */
export function OrderFormView({ kind: key, orderId }: { kind: OrderKindKey; orderId?: string }) {
  const k = ORDER_KINDS[key];
  const { perms, href } = useCompany();
  // The form keeps its own branch, so nothing here follows the working branch: changing it in the
  // top bar never reloads, unmounts or replaces an open entry (docs/OPERATIONAL_VIEWS.md).
  const order = useOrders<Order>(k, orderId ?? "", { enabled: !!orderId, anyBranch: true });
  const canStart = useKeepOpen(orderId ? true : can(perms, k.resource, "CREATE"));
  const options = useOrders<OrderOptions>(k, "options", { enabled: canStart, anyBranch: true });
  const title = orderId ? `Edit draft ${k.noun}` : `New ${k.noun}`;

  return (
    <OrderPage kind={k} title={title} bare entry>
      <PageHeader
        title={title}
        crumbs={[
          { label: moduleLabel(k) },
          { label: k.title, href: href(orderHref(k)) },
          ...(orderId ? [{ label: "Draft", href: href(orderHref(k, orderId)) }, { label: "Edit" }] : [{ label: "New" }]),
        ]}
      />
      {!canStart ? (
        <Alert tone="error" title={`You cannot create ${k.title.toLowerCase()} here`}>
          Your roles do not include creating {k.title.toLowerCase()} at any branch of this company.
        </Alert>
      ) : orderId ? (
        <Loaded query={order} rows={8}>
          {(o) => (
            <KeepOpen
              open={o.can.edit}
              closed={
                <Alert tone="error" title={`This ${k.noun} cannot be edited`}>
                  {o.status === "draft" ? `Your roles do not include editing ${k.title.toLowerCase()} at ${o.branch.name}.` : "Only drafts can be edited."}{" "}
                  <Link href={href(orderHref(k, o.id))} className="text-primary hover:underline">
                    Open it
                  </Link>
                </Alert>
              }
            >
              <Loaded query={options} rows={8}>
                {(opts) => <OrderForm key={o.version} k={k} options={opts} order={o} onReload={() => order.refetch()} />}
              </Loaded>
            </KeepOpen>
          )}
        </Loaded>
      ) : (
        <Loaded query={options} rows={8}>
          {(opts) => <OrderForm k={k} options={opts} />}
        </Loaded>
      )}
    </OrderPage>
  );
}

type LineDraft = {
  key: string;
  itemId: string | null;
  description: string;
  hsn: string;
  quantity: string;
  unit: string;
  rate: string;
  discountPct: string;
  gstRate: string;
};

let lineSeq = 0;
const newKey = () => `l${++lineSeq}`;
const blankLine = (): LineDraft => ({
  key: newKey(), itemId: null, description: "", hsn: "", quantity: "1", unit: "NOS", rate: "", discountPct: "0", gstRate: "18.00",
});

/** How many days after the date the second date falls by default. */
const DEFAULT_DAYS: Record<OrderKindKey, number> = { quotation: 15, sales_order: 7, purchase_order: 7 };

const FORM_FIELDS = ["branchId", "businessTypeId", "partyId", "orderDate", "untilDate", "placeOfSupply", "reference", "notes", "lines"];

type PickedParty = Omit<Party, "creditDays"> & { creditDays?: number };

function OrderForm({ k, options, order, onReload }: { k: OrderKind; options: OrderOptions; order?: Order; onReload?: () => void }) {
  const { perms, href, company, companyId } = useCompany();
  const router = useRouter();
  const { call, refresh } = useOrdersCall(k, { anyBranch: true });
  const purchase = k.module === "purchase";
  const entry = useEntryContext(options, order ? { ...order, linked: !!order.source } : undefined, k.resource);
  const { branches, branchId, setBranchId, typeId, setTypeId } = entry;
  const [party, setParty] = useState<PickedParty | null>(order ? { ...order.party, id: order.partyId } : null);
  const yearDates = formYearDates(companyId, options.today, company.fiscalYearStart);
  const [orderDate, setOrderDate] = useState(order?.orderDate ?? yearDates.max);
  const [untilDate, setUntilDate] = useState(order?.untilDate ?? addDays(options.today, DEFAULT_DAYS[k.key]));
  const [pos, setPos] = useState(order?.placeOfSupply ?? "");
  const [reverseCharge, setReverseCharge] = useState(order?.reverseCharge ?? false);
  const [reference, setReference] = useState(order?.reference ?? "");
  const [notes, setNotes] = useState(order?.notes ?? "");
  const [lines, setLines] = useState<LineDraft[]>(() =>
    order
      ? order.lines.map((l) => ({
          key: newKey(), itemId: l.itemId, description: l.description, hsn: l.hsn, quantity: trimZeros(l.quantity), unit: l.unit,
          rate: l.rate, discountPct: trimZeros(l.discountPct), gstRate: l.gstRate,
        }))
      : [blankLine()],
  );
  const identity = useRequestIdentity();
  const [newParty, setNewParty] = useState(false);

  const branch = options.branches.find((b) => b.id === branchId);
  // Purchase: the goods are received at the branch unless another state is chosen; tax follows the supplier's state.
  const placeOfSupply = pos || (purchase ? (branch?.stateCode ?? "") : "");
  const intra = purchase ? !!party && party.stateCode === placeOfSupply : !!branch?.stateCode && placeOfSupply === branch.stateCode;
  const noGst = purchase && !!party && !party.gstin && !reverseCharge;
  const amounts = useMemo(
    () =>
      lines.map((l): LineAmounts | null => {
        const qty = parseFixed(l.quantity, 3), rate = parseFixed(l.rate, 2), disc = parseFixed(l.discountPct || "0", 2);
        const gst = noGst ? BigInt(0) : parseFixed(l.gstRate, 2);
        if (qty === null || rate === null || disc === null || gst === null || disc > BigInt(10000)) return null;
        return computeLineOn(orderDate, qty, rate, disc, gst, intra);
      }),
    [lines, intra, noGst, orderDate],
  );
  const totals = computeTotals(amounts.filter((a): a is LineAmounts => a !== null), reverseCharge);
  const canApprove = !!branchId && can(perms, k.resource, "APPROVE", branchId);
  const canAddParty = can(perms, purchase ? "purchase.supplier" : "sales.customer", "CREATE");

  const pickParty = (c: PickedParty) => {
    setParty(c);
    setPos(purchase ? "" : c.stateCode);
  };
  const setLine = (key: string, patch: Partial<LineDraft>) => setLines((ls) => ls.map((l) => (l.key === key ? { ...l, ...patch } : l)));

  // What would be saved: sent on save, and compared to find unsaved work.
  const body = {
    branchId: branchId || null,
    businessTypeId: typeId || null,
    partyId: party?.id ?? null,
    orderDate,
    untilDate,
    placeOfSupply: pos,
    reverseCharge,
    reference,
    notes,
    version: order?.version ?? 0,
    lines: lines.map((l) => ({
      itemId: l.itemId, description: l.description, hsn: l.hsn, quantity: l.quantity, unit: l.unit, rate: l.rate,
      discountPct: l.discountPct, gstRate: noGst ? "0.00" : l.gstRate,
    })),
  };

  const save = useMutation({
    mutationFn: async (approve: boolean) => {
      assertRequestIdentity(!order, identity.key);
      const { id } = order
        ? await call<{ id: string }>(order.id, "PUT", body)
        : await call<{ id: string }>("", "POST", body, { "Idempotency-Key": identity.key });
      if (!approve) return { id, number: null, approveError: null };
      try {
        const { number } = await call<{ number: string }>(`${id}/approve`, "POST");
        return { id, number, approveError: null };
      } catch (e) {
        return { id, number: null, approveError: e };
      }
    },
    onSuccess: ({ id, number, approveError }) => {
      refresh();
      if (approveError) toast.error(`Saved as a draft, but not approved: ${errorMessage(approveError)}`);
      else toast.success(number ? `${k.singular} ${number} approved.` : "Draft saved.");
      router.push(href(orderHref(k, id)));
    },
  });

  const tracked = useTrackedChanges(body, save.isSuccess);
  // Nothing is sent while the branch or type still has to be chosen, or may no longer be used.
  const submit = (approve: boolean) => {
    if (!order && !identity.ready) return;
    if (!entry.blocked && !save.isPending) save.mutate(approve);
  };
  const errors = fieldErrors(save.error);
  const general = formError(save.error, [...FORM_FIELDS, ...Object.keys(errors).filter((e) => e.startsWith("lines."))]);
  const stale = save.error instanceof ApiError && save.error.code === "stale";
  const lineError = (i: number, f: string) => errors[`lines.${i}.${f}`];
  const word = k.party.toLowerCase();

  return (
    <form
      {...tracked.formProps}
      className="space-y-6 pb-4"
      onSubmit={(e) => {
        e.preventDefault();
        submit(false);
      }}
      onKeyDown={(e) => {
        if (e.key === "Enter" && (e.target as HTMLElement).tagName === "INPUT") e.preventDefault();
      }}
    >
      {!order && <RequestIdentityAlert error={identity.error} onRetry={identity.retry} />}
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

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)]">
        <Card>
          <CardHeader title={k.partyHeading} />
          <CardBody>
            {party ? (
              <div className="flex items-start justify-between gap-3 rounded-lg border bg-muted/30 p-3">
                <div className="min-w-0 space-y-1 text-sm">
                  <div className="font-medium">{party.name}</div>
                  <div className="text-[0.8125rem] text-muted-foreground">
                    {[party.address.line1, party.address.line2, party.address.city, party.address.postalCode].filter(Boolean).join(", ")}
                  </div>
                  <div className="flex flex-wrap items-center gap-2 pt-1 text-[0.8125rem]">
                    {party.gstin ? <code>{party.gstin}</code> : <Badge tone="neutral">Unregistered</Badge>}
                    <span className="text-muted-foreground">{party.state}</span>
                  </div>
                </div>
                <Button type="button" variant="ghost" size="sm" onClick={() => setParty(null)}>
                  Change
                </Button>
              </div>
            ) : (
              <Field label={k.party} htmlFor="ord-party" error={errors.partyId}>
                <Lookup<Party>
                  module={k.module}
                  id="ord-party"
                  autoFocus
                  placeholder="Search by name, code or GSTIN…"
                  path={(q) => `${k.path}/parties?q=${encodeURIComponent(q)}`}
                  invalid={!!errors.partyId}
                  onPick={pickParty}
                  render={(c) => (
                    <>
                      <div className="font-medium">{c.name}</div>
                      <div className="text-[0.75rem] text-muted-foreground">
                        {c.code} · {c.gstin || "Unregistered"} · {c.address.city ? `${c.address.city}, ` : ""}
                        {c.state}
                      </div>
                    </>
                  )}
                  footer={
                    canAddParty
                      ? (close) => (
                          <button
                            type="button"
                            className="flex w-full items-center gap-2 border-t px-3 py-2 text-left text-sm text-primary hover:bg-hover"
                            onMouseDown={(e) => e.preventDefault()}
                            onClick={() => {
                              close();
                              setNewParty(true);
                            }}
                          >
                            <Plus className="size-4" />
                            Add a new {word}
                          </button>
                        )
                      : undefined
                  }
                  empty={
                    <span className="flex items-center gap-2">
                      <UserRound className="size-4" />
                      No active {word} matches.
                    </span>
                  }
                />
              </Field>
            )}
            <div className="mt-4 grid gap-4 sm:grid-cols-2">
              <Field
                label="Place of supply"
                htmlFor="ord-pos"
                error={errors.placeOfSupply}
                hint={
                  purchase
                    ? "Where the goods are received. Usually the branch's state."
                    : party?.gstin
                      ? "Fixed by the customer's GSTIN."
                      : "Where the goods or services are delivered."
                }
              >
                <Select
                  id="ord-pos"
                  value={placeOfSupply}
                  disabled={!party || (!purchase && !!party.gstin)}
                  aria-invalid={!!errors.placeOfSupply}
                  onChange={(e) => setPos(e.target.value)}
                >
                  <option value="">—</option>
                  {options.states
                    .filter((s) => !purchase || s.code !== "96")
                    .map((s) => (
                      <option key={s.code} value={s.code}>
                        {s.code} · {s.name}
                      </option>
                    ))}
                </Select>
              </Field>
              <Field
                label="Reference"
                htmlFor="ord-ref"
                error={errors.reference}
                hint={purchase ? "Your indent or enquiry number, for example." : "The customer's enquiry or PO number, for example."}
              >
                <Input id="ord-ref" maxLength={40} value={reference} aria-invalid={!!errors.reference} onChange={(e) => setReference(e.target.value)} />
              </Field>
            </div>
            {purchase && (
              <>
                <div className="mt-4 flex items-start justify-between gap-4 rounded-lg border p-3">
                  <div>
                    <label htmlFor="ord-rcm" className="text-sm font-medium">
                      Reverse charge
                    </label>
                    <p className="text-[0.8125rem] text-muted-foreground">We pay the GST to the government instead of the supplier.</p>
                  </div>
                  <Switch id="ord-rcm" checked={reverseCharge} onCheckedChange={setReverseCharge} />
                </div>
                {noGst && (
                  <Alert className="mt-3" title="An unregistered or foreign supplier does not charge GST">
                    Lines are taken at 0%. Turn on reverse charge if GST is payable by you on this purchase.
                  </Alert>
                )}
              </>
            )}
          </CardBody>
        </Card>

        <Card>
          <CardHeader title={k.singular} description={order?.number ?? `The number is given when the ${k.noun} is approved.`} />
          <CardBody className="grid gap-4 sm:grid-cols-2">
            <Field label={purchase ? "Receiving branch" : "Branch"} htmlFor="ord-branch" error={errors.branchId} hint={entry.branchLocked ? ENTRY_TEXT.locked : undefined}>
              <Select id="ord-branch" value={branchId} disabled={entry.branchLocked} aria-invalid={!!errors.branchId} onChange={(e) => setBranchId(e.target.value)}>
                {branches.length === 0 && <option value="">No branch available</option>}
                {branches.length > 0 && !branchId && <option value="">Choose a branch</option>}
                {branches.map((b) => (
                  <option key={b.id} value={b.id}>
                    {b.name}
                  </option>
                ))}
              </Select>
            </Field>
            {entry.showType ? (
              <Field label="Line of business" htmlFor="ord-type" error={errors.businessTypeId} hint={entry.typeLocked ? ENTRY_TEXT.locked : undefined}>
                <Select id="ord-type" value={typeId} disabled={entry.typeLocked} aria-invalid={!!errors.businessTypeId} onChange={(e) => setTypeId(e.target.value)}>
                  {!entry.typeChoices.some((t) => t.id === typeId) && <option value="">{entry.typeLocked ? "" : "Choose a line of business"}</option>}
                  {entry.typeChoices.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.label}
                    </option>
                  ))}
                </Select>
              </Field>
            ) : (
              <div className="hidden sm:block" />
            )}
            {(entry.notReady || entry.noBranch) && (
              <Alert tone="error" className="sm:col-span-2" title={entry.noBranch ? "No branch available" : "This branch is not set up yet"}>
                {entry.noBranch ? ENTRY_TEXT.noBranch : ENTRY_TEXT.notReady}
              </Alert>
            )}
            {(entry.refused || entry.pendingText) && (
              <Alert tone="error" className="sm:col-span-2" title="Choose the branch for this entry">
                {entry.refused ?? entry.pendingText}
              </Alert>
            )}
            {entry.typeText && (
              <Alert tone="error" className="sm:col-span-2" title="Choose the line of business for this entry">
                {entry.typeText}
              </Alert>
            )}
            {entry.revokedText && (
              <Alert tone="error" className="sm:col-span-2" title="This entry cannot be saved here now">
                {entry.revokedText}
              </Alert>
            )}
            {entry.compatText && (
              <Alert tone="info" className="sm:col-span-2" title="Compatibility mode">
                {entry.compatText}
              </Alert>
            )}
            {entry.differsText && (
              <Alert tone="info" className="sm:col-span-2">
                {entry.differsText}
              </Alert>
            )}
            <Field label="Date" htmlFor="ord-date" error={errors.orderDate}>
              <Input
                id="ord-date"
                type="date"
                required
                min={yearDates.min}
                max={yearDates.max}
                value={orderDate}
                aria-invalid={!!errors.orderDate}
                onChange={(e) => {
                  setOrderDate(e.target.value);
                  if (untilDate < e.target.value) setUntilDate(e.target.value);
                }}
              />
            </Field>
            <Field label={k.untilLabel} htmlFor="ord-until" error={errors.untilDate}>
              <Input
                id="ord-until"
                type="date"
                required
                min={orderDate}
                value={untilDate}
                aria-invalid={!!errors.untilDate}
                onChange={(e) => setUntilDate(e.target.value)}
              />
            </Field>
            <div className="sm:col-span-2">
              {!branch?.stateCode ? (
                <Alert tone="error" title="GST cannot be worked out yet">
                  Set the state of {branch?.name ?? "the branch"} in Administration › Branches.
                </Alert>
              ) : (
                <div className="flex flex-wrap items-center gap-2 text-[0.8125rem] text-muted-foreground">
                  <Building2 className="size-4" />
                  {purchase ? `Received at ${branch.name}` : `Supply from ${options.states.find((s) => s.code === branch.stateCode)?.name}`}
                  {placeOfSupply && party && (
                    <Badge tone={intra ? "primary" : "neutral"}>
                      {!purchase && placeOfSupply === "96"
                        ? "Export · IGST"
                        : intra
                          ? `Within the state · ${taxLabel(orderDate, true)}`
                          : purchase
                            ? `From another state · ${taxLabel(orderDate, false)}`
                            : `To another state · ${taxLabel(orderDate, false)}`}
                    </Badge>
                  )}
                  {reverseCharge && <Badge tone="warning">Reverse charge</Badge>}
                </div>
              )}
            </div>
          </CardBody>
        </Card>
      </div>

      <Card className="overflow-visible">
        <CardHeader
          title="Lines"
          description="Pick an item or type a description. Amounts are before tax; the totals below add it."
          action={
            <Button type="button" variant="outline" size="sm" onClick={() => setLines((ls) => [...ls, blankLine()])} disabled={lines.length >= 200}>
              <Plus />
              Add line
            </Button>
          }
        />
        {errors.lines && <p className="px-5 pt-2 text-[0.8125rem] text-destructive">{errors.lines}</p>}
        <div className="overflow-x-auto px-2 pb-2 pt-3">
          <table className="w-full min-w-[60rem] text-sm">
            <thead className="text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="w-8 px-2 py-2 font-medium">#</th>
                <th className="px-2 py-2 font-medium">Item or description</th>
                <th className="w-24 px-2 py-2 font-medium">HSN/SAC</th>
                <th className="w-24 px-2 py-2 text-right font-medium">Qty</th>
                <th className="w-20 px-2 py-2 font-medium">Unit</th>
                <th className="w-28 px-2 py-2 text-right font-medium">Rate</th>
                <th className="w-20 px-2 py-2 text-right font-medium">Disc %</th>
                <th className="w-24 px-2 py-2 font-medium">{taxRateHeading(orderDate)}</th>
                <th className="w-28 px-2 py-2 text-right font-medium">Taxable</th>
                <th className="w-28 px-2 py-2 text-right font-medium">{withTaxHeading(orderDate)}</th>
                <th className="w-10 px-1 py-2">
                  <span className="sr-only">Remove</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {lines.map((l, i) => {
                const a = amounts[i];
                const cell = "h-9 px-2 text-[0.8125rem]";
                return (
                  <tr key={l.key} className="border-t align-top">
                    <td className="px-2 py-2.5 text-muted-foreground tabular-nums">{i + 1}</td>
                    <td className="px-2 py-1.5">
                      <Lookup<ItemOption>
                        module={k.module}
                        id={`line-${l.key}-desc`}
                        ariaLabel={`Line ${i + 1} description`}
                        className={cell}
                        placeholder="Search items or type a description"
                        value={l.description}
                        onValueChange={(v) => setLine(l.key, { description: v })}
                        path={(q) => `${k.path}/items?q=${encodeURIComponent(q)}`}
                        invalid={!!lineError(i, "description")}
                        onPick={(it) =>
                          setLine(l.key, { itemId: it.id, description: it.name, hsn: it.hsn, unit: it.unit, rate: it.rate, gstRate: defaultGST(options.taxRules, it.hsn, orderDate, it.gstRate) })
                        }
                        render={(it) => (
                          <>
                            <div className="font-medium">{it.name}</div>
                            <div className="text-[0.75rem] text-muted-foreground">
                              {it.code} · HSN {it.hsn} · ₹{formatAmount(it.rate)} per {it.unit} · GST {trimZeros(it.gstRate)}%
                            </div>
                          </>
                        )}
                      />
                      <CellError text={lineError(i, "description")} />
                    </td>
                    <td className="px-2 py-1.5">
                      <Input
                        aria-label={`Line ${i + 1} HSN or SAC code`}
                        className={cn(cell, "font-mono")}
                        inputMode="numeric"
                        maxLength={8}
                        value={l.hsn}
                        aria-invalid={!!lineError(i, "hsn")}
                        onChange={(e) => setLine(l.key, { hsn: e.target.value.replace(/\D/g, "") })}
                      />
                      <CellError text={lineError(i, "hsn")} />
                    </td>
                    <td className="px-2 py-1.5">
                      <Input
                        aria-label={`Line ${i + 1} quantity`}
                        className={cn(cell, "text-right tabular-nums")}
                        inputMode="decimal"
                        value={l.quantity}
                        aria-invalid={!!lineError(i, "quantity") || parseFixed(l.quantity, 3) === null}
                        onChange={(e) => setLine(l.key, { quantity: e.target.value })}
                      />
                      <CellError text={lineError(i, "quantity")} />
                    </td>
                    <td className="px-2 py-1.5">
                      <Input
                        aria-label={`Line ${i + 1} unit`}
                        className={cn(cell, "uppercase")}
                        maxLength={8}
                        value={l.unit}
                        aria-invalid={!!lineError(i, "unit")}
                        onChange={(e) => setLine(l.key, { unit: e.target.value.toUpperCase() })}
                      />
                      <CellError text={lineError(i, "unit")} />
                    </td>
                    <td className="px-2 py-1.5">
                      <Input
                        aria-label={`Line ${i + 1} rate`}
                        className={cn(cell, "text-right tabular-nums")}
                        inputMode="decimal"
                        placeholder="0.00"
                        value={l.rate}
                        aria-invalid={!!lineError(i, "rate") || (l.rate !== "" && parseFixed(l.rate, 2) === null)}
                        onChange={(e) => setLine(l.key, { rate: e.target.value })}
                        onBlur={() => {
                          const v = parseFixed(l.rate, 2);
                          if (v !== null) setLine(l.key, { rate: formatFixed(v, 2) });
                        }}
                      />
                      <CellError text={lineError(i, "rate")} />
                    </td>
                    <td className="px-2 py-1.5">
                      <Input
                        aria-label={`Line ${i + 1} discount percent`}
                        className={cn(cell, "text-right tabular-nums")}
                        inputMode="decimal"
                        value={l.discountPct}
                        aria-invalid={!!lineError(i, "discountPct")}
                        onChange={(e) => setLine(l.key, { discountPct: e.target.value })}
                      />
                      <CellError text={lineError(i, "discountPct")} />
                    </td>
                    <td className="px-2 py-1.5">
                      <Select
                        aria-label={`Line ${i + 1} ${taxRateHeading(orderDate)} rate`}
                        className="[&_select]:h-9 [&_select]:text-[0.8125rem]"
                        value={l.gstRate}
                        aria-invalid={!!lineError(i, "gstRate")}
                        disabled={noGst}
                        onChange={(e) => setLine(l.key, { gstRate: e.target.value })}
                      >
                        {slabsOn(options.gstRates, options.taxRules, orderDate, l.gstRate).map((r) => (
                          <option key={r} value={r}>
                            {trimZeros(r)}%
                          </option>
                        ))}
                      </Select>
                      <CellError text={lineError(i, "gstRate")} />
                      {!noGst && <TaxHint rules={options.taxRules} hsn={l.hsn} date={orderDate} rate={l.gstRate} onUse={(r) => setLine(l.key, { gstRate: r })} />}
                    </td>
                    <td className="px-2 py-2.5 text-right tabular-nums">{a ? formatAmount(a.taxable) : "—"}</td>
                    <td className="px-2 py-2.5 text-right font-medium tabular-nums">{a ? formatAmount(a.total) : "—"}</td>
                    <td className="px-1 py-1.5">
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        aria-label={`Remove line ${i + 1}`}
                        disabled={lines.length === 1}
                        onClick={() => setLines((ls) => ls.filter((x) => x.key !== l.key))}
                      >
                        <Trash2 className="text-muted-foreground" />
                      </Button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </Card>

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_24rem]">
        <Card>
          <CardHeader title="Notes" description={purchase ? "Printed on the order: delivery address, terms, contact." : "Printed on the document: terms, delivery details, validity."} />
          <CardBody>
            <Textarea
              aria-label="Notes"
              rows={5}
              maxLength={1000}
              value={notes}
              aria-invalid={!!errors.notes}
              onChange={(e) => setNotes(e.target.value)}
            />
            {errors.notes && <p className="mt-1 text-[0.8125rem] text-destructive">{errors.notes}</p>}
          </CardBody>
        </Card>
        <Card>
          <CardBody className="space-y-2 text-sm">
            <TotalRow label="Taxable value" value={totals.subtotal} />
            {usesGST(orderDate) && intra ? (
              <>
                <TotalRow label="CGST" value={totals.cgst} />
                <TotalRow label="SGST" value={totals.sgst} />
              </>
            ) : (
              <TotalRow label={taxLabel(orderDate, intra)} value={intra ? totals.cgst : totals.igst} />
            )}
            {reverseCharge && <TotalRow label="Less GST under reverse charge" value={-(totals.cgst + totals.sgst + totals.igst)} muted />}
            <TotalRow label="Round off" value={totals.roundOff} muted />
            <div className="flex items-baseline justify-between border-t pt-3">
              <span className="font-semibold">Total</span>
              <span className="text-xl font-semibold tabular-nums">₹{formatAmount(totals.total)}</span>
            </div>
            <p className="text-[0.75rem] text-muted-foreground">{amountInWords(formatFixed(totals.total, 2))}</p>
            {amounts.some((a) => a === null) && (
              <p className="text-[0.75rem] text-destructive">Lines with a missing or invalid quantity, rate or discount are left out until fixed.</p>
            )}
          </CardBody>
        </Card>
      </div>

      <div className="sticky bottom-4 z-20">
        <Card className="flex flex-wrap items-center justify-end gap-2 px-4 py-3 shadow-lg">
          <span className="mr-auto text-[0.8125rem] text-muted-foreground">
            {order ? `Draft · saved by ${order.updatedBy ?? order.createdBy}` : "Not saved yet"}
          </span>
          <Link href={href(orderHref(k, order?.id ?? ""))} className={buttonClass("ghost")}>
            Cancel
          </Link>
          <Button type="submit" variant={canApprove ? "outline" : "primary"} disabled={entry.blocked || (!order && !identity.ready)} loading={save.isPending && save.variables === false}>
            Save draft
          </Button>
          {canApprove && (
            <Button type="button" loading={save.isPending && save.variables === true} disabled={save.isPending || entry.blocked || (!order && !identity.ready)} onClick={() => submit(true)}>
              Save and approve
            </Button>
          )}
        </Card>
      </div>

      {newParty &&
        (purchase ? (
          <SupplierDialog supplier={null} onClose={() => setNewParty(false)} onSaved={pickParty} />
        ) : (
          <CustomerDialog customer={null} onClose={() => setNewParty(false)} onSaved={pickParty} />
        ))}
    </form>
  );
}

function TotalRow({ label, value, muted }: { label: string; value: bigint; muted?: boolean }) {
  return (
    <div className={cn("flex justify-between", muted && "text-muted-foreground")}>
      <span>{label}</span>
      <span className="tabular-nums">{formatAmount(value)}</span>
    </div>
  );
}

function CellError({ text }: { text?: string }) {
  return text ? <p className="mt-1 text-[0.75rem] leading-tight text-destructive">{text}</p> : null;
}

