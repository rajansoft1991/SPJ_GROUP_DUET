"use client";

import { tdsRule } from "@/lib/tax-rules";
import Link from "next/link";
import { useParams, useRouter, useSearchParams } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { RotateCw, X } from "lucide-react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import { can } from "@/lib/permissions";
import {
  formatAmount,
  formatFixed,
  KIND_LABEL,
  parseFixed,
  rupees,
  useFinance,
  useFinanceCall,
  type OpenDocument,
  type OpenDocuments,
  type Party,
  type Payment,
  type PaymentKind,
  type PaymentMode,
  type PaymentOptions,
  tdsOn,
} from "@/lib/finance";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Select, Textarea } from "@/components/ui/controls";
import { Alert, Card, CardBody, CardHeader, Skeleton } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { useTrackedChanges } from "@/lib/unsaved";
import { refusedText, startBranch, useBranchGuard, useKeepOpen, withOwnBranch } from "@/lib/form-context";
import { formYearDates, loadFiscalYear, workingFiscalYear, workingYearBounds } from "@/lib/fiscal-year";
import { KeepOpen } from "@/components/documents/shared";
import { RequestIdentityAlert } from "@/components/documents/request-identity-alert";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";
import { PageHeader } from "@/components/shell/page-header";
import { fieldErrors, FinancePage, formatDate, formError, Loaded, Lookup, Segmented } from "./shared";

const ZERO = BigInt(0);
const amount = (s: string) => (s.trim() === "" ? ZERO : parseFixed(s, 2));
const isPositive = (s: string) => /[1-9]/.test(s) && !s.startsWith("-");

/** New receipt or payment, or a draft to edit. A new one can start from an invoice or bill: ?kind, branch, party, partyName, doc, amount. */
export function PaymentFormView({ paymentId }: { paymentId?: string }) {
  const { perms, href } = useCompany();
  // The form keeps its own branch, so nothing here follows the working branch: changing it in the
  // top bar never reloads, unmounts or replaces an open entry (docs/OPERATIONAL_VIEWS.md).
  const params = useSearchParams();
  const payment = useFinance<Payment>(`payments/${paymentId}`, { enabled: !!paymentId, anyBranch: true });
  const canStart = useKeepOpen(paymentId ? true : can(perms, "finance.payment", "CREATE"));
  const options = useFinance<PaymentOptions>("payments/options", { enabled: canStart, anyBranch: true });
  const kind = (params.get("kind") === "payment" ? "payment" : "receipt") as PaymentKind;
  const title = paymentId ? "Edit draft" : kind === "receipt" ? "Record a receipt" : "Pay a supplier";

  return (
    <FinancePage resource="finance.payment" title={title} bare entry>
      <PageHeader
        title={title}
        crumbs={[
          { label: "Finance" },
          { label: "Payments and receipts", href: href("finance/payments") },
          ...(paymentId ? [{ label: "Draft", href: href(`finance/payments/${paymentId}`) }, { label: "Edit" }] : [{ label: "New" }]),
        ]}
      />
      {!canStart ? (
        <Alert tone="error" title="You cannot record payments or receipts here">
          Your roles do not include creating payments and receipts at any branch of this company.
        </Alert>
      ) : paymentId ? (
        <Loaded query={payment} rows={8}>
          {(d) => (
            <KeepOpen
              open={d.can.edit}
              closed={
                <Alert tone="error" title="This cannot be edited">
                  {d.status === "draft"
                    ? `Your roles do not include editing payments and receipts at ${d.branch.name}.`
                    : "Only drafts can be edited. An approved one can be allocated to other invoices or bills, or cancelled."}{" "}
                  <Link href={href(`finance/payments/${d.id}`)} className="text-primary hover:underline">
                    Open it
                  </Link>
                </Alert>
              }
            >
              <Loaded query={options} rows={8}>
                {(o) => <PaymentForm key={d.version} options={o} payment={d} kind={d.kind} onReload={() => payment.refetch()} />}
              </Loaded>
            </KeepOpen>
          )}
        </Loaded>
      ) : (
        <Loaded query={options} rows={8}>
          {(o) => (
            <PaymentForm
              key={kind}
              options={o}
              kind={kind}
              start={{
                branch: params.get("branch") ?? "",
                party: params.get("party") && params.get("partyName") ? { id: params.get("party")!, name: params.get("partyName")! } : null,
                doc: params.get("doc") ?? "",
                amount: params.get("amount") ?? "",
              }}
            />
          )}
        </Loaded>
      )}
    </FinancePage>
  );
}

type Start = { branch: string; party: { id: string; name: string } | null; doc: string; amount: string };

const FORM_FIELDS = [
  "kind",
  "branchId",
  "partyId",
  "accountId",
  "date",
  "amount",
  "mode",
  "instrumentNo",
  "instrumentDate",
  "reference",
  "narration",
  "allocations",
  "tdsSection",
  "tdsRate",
  "tdsBase",
  "tdsAmount",
];

function PaymentForm({
  options,
  kind,
  payment,
  start,
  onReload,
}: {
  options: PaymentOptions;
  kind: PaymentKind;
  payment?: Payment;
  start?: Start;
  onReload?: () => void;
}) {
  const { perms, branchId: workingBranch, pending, company, companyId, href } = useCompany();
  const router = useRouter();
  const { call, refresh } = useFinanceCall({ anyBranch: true });
  const allowed = options.branches.filter((b) => (payment ? b.canEdit : b.canCreate));
  // A payment opened for a document starts at its branch; otherwise the working branch, never
  // another one by itself (docs/OPERATIONAL_VIEWS.md, context resolution).
  const [first] = useState(() =>
    payment
      ? { branchId: payment.branch.id, refused: false }
      : allowed.some((b) => b.id === start?.branch)
        ? { branchId: start!.branch, refused: false }
        : startBranch(allowed, workingBranch, pending),
  );
  const [branchId, setBranchId] = useState(first.branchId);
  // The entry's own branch stays listed when the user may no longer use it, with the reason.
  const branches = withOwnBranch(allowed, options.branches, branchId, company);
  const branchGuard = useBranchGuard("finance.payment", branchId, !!payment, options.branches, true);
  const [party, setParty] = useState<{ id: string; name: string } | null>(
    payment ? { id: payment.party.id, name: payment.party.name } : (start?.party ?? null),
  );
  const bank = options.accounts.find((a) => !a.cash) ?? options.accounts[0];
  const [accountId, setAccountId] = useState(payment?.account.id ?? bank?.id ?? "");
  const yearDates = formYearDates(companyId, options.today, company.fiscalYearStart);
  const yearEnd = workingYearBounds(workingFiscalYear() ?? loadFiscalYear(companyId) ?? "", company.fiscalYearStart)?.max ?? yearDates.max;
  const [date, setDate] = useState(payment?.date ?? yearDates.max);
  const [total, setTotal] = useState(payment?.amount ?? start?.amount ?? "");
  const [mode, setMode] = useState<PaymentMode>(payment?.mode ?? "transfer");
  const [instrumentNo, setInstrumentNo] = useState(payment?.instrumentNo ?? "");
  const [instrumentDate, setInstrumentDate] = useState(payment?.instrumentDate ?? "");
  const [reference, setReference] = useState(payment?.reference ?? "");
  const [narration, setNarration] = useState(payment?.narration ?? "");
  const [tdsSection, setTdsSection] = useState(payment?.tdsSection ?? "");
  const [tdsRate, setTdsRate] = useState(payment?.tdsSection ? payment.tdsRate : "");
  const [tdsBase, setTdsBase] = useState(payment?.tdsSection ? payment.tdsBase : "");
  const [tdsAmount, setTdsAmount] = useState(payment?.tdsSection ? payment.tdsAmount : "");
  const identity = useRequestIdentity();
  const canApprove = !!branchId && can(perms, "finance.payment", "APPROVE", branchId);
  const future = date > options.today;
  const party_ = kind === "receipt" ? "customer" : "supplier";

  // The allocations belong to one party at one branch: changing either starts them afresh.
  const context = `${party?.id ?? ""}|${branchId}`;
  const startContext = payment ? `${payment.party.id}|${payment.branch.id}` : `${start?.party?.id ?? ""}|${start?.branch ?? ""}`;
  const docs = useFinance<OpenDocuments>(
    `payments/open-documents?kind=${kind}&party=${party?.id ?? ""}&branch=${branchId}${payment ? `&payment=${payment.id}` : ""}`,
    { enabled: !!party && !!branchId, anyBranch: true }, // the entry's own branch, not the working one
  );
  const [edited, setEdited] = useState<{ context: string; map: Record<string, string> } | null>(null);
  let allocs: Record<string, string> = {};
  if (edited?.context === context) allocs = edited.map;
  else if (context === startContext) {
    if (payment) allocs = Object.fromEntries(payment.allocations.map((a) => [a.docId, a.amount]));
    else if (start?.doc) {
      const d = docs.data?.items.find((x) => x.id === start.doc);
      if (d) allocs = { [d.id]: d.outstanding };
    }
  }
  const setAllocs = (map: Record<string, string>) => setEdited({ context, map });

  const totalPaise = amount(total);
  const allocated = Object.values(allocs).reduce((t, v) => t + (amount(v) ?? ZERO), ZERO);
  const onAccount = (totalPaise ?? ZERO) - allocated;
  const badAlloc = Object.values(allocs).some((v) => amount(v) === null);
  const withTDS = kind === "payment" && tdsSection !== "";
  const section = options.tdsSections.find((t) => t.code === tdsSection);
  const dated = tdsRule(options.taxRules, tdsSection, date);
  const ratePct = tdsRate.trim() === "" ? null : parseFixed(tdsRate, 2);
  const basePaise = tdsBase.trim() === "" ? totalPaise : amount(tdsBase);
  const suggested = ratePct !== null && basePaise !== null ? tdsOn(basePaise, ratePct) : null;
  const tdsPaise = !withTDS ? ZERO : tdsAmount.trim() === "" ? suggested : amount(tdsAmount);

  // What would be saved: sent on save, and compared to find unsaved work.
  const body = {
    kind,
    branchId: branchId || null,
    partyId: party?.id ?? null,
    accountId: accountId || null,
    date,
    amount: total,
    mode,
    instrumentNo: mode === "cash" ? "" : instrumentNo,
    instrumentDate: mode === "cash" ? "" : instrumentDate,
    reference,
    narration,
    tdsSection: withTDS ? tdsSection : "",
    tdsRate: withTDS ? tdsRate : "",
    tdsBase: withTDS ? (tdsBase.trim() === "" ? total : tdsBase) : "",
    tdsAmount: withTDS ? tdsAmount : "",
    version: payment?.version ?? 0,
    allocations: Object.entries(allocs)
      .filter(([, v]) => v.trim() !== "")
      .map(([docId, v]) => ({ docId, amount: v })),
  };

  const save = useMutation({
    mutationFn: async (approve: boolean) => {
      assertRequestIdentity(!payment, identity.key);
      const saved = payment
        ? await call<{ id: string; version: number }>(`payments/${payment.id}`, "PUT", body)
        : await call<{ id: string; version: number }>("payments", "POST", body, { "Idempotency-Key": identity.key });
      const id = saved.id;
      if (!approve) return { id, number: null, approveError: null };
      try {
        const { number } = await call<{ number: string }>(`payments/${id}/approve`, "POST", { version: saved.version });
        return { id, number, approveError: null };
      } catch (e) {
        return { id, number: null, approveError: e };
      }
    },
    onSuccess: ({ id, number, approveError }) => {
      refresh();
      if (approveError) toast.error(`Saved as a draft, but not approved: ${errorMessage(approveError)}`, { duration: 10000 });
      else toast.success(number ? `${KIND_LABEL[kind]} ${number} approved and posted.` : "Draft saved.");
      router.push(href(`finance/payments/${id}`));
    },
  });

  const errors = fieldErrors(save.error);
  // The table shows each allocation's error against its document, by the order the request sent them.
  const sent = Object.entries(allocs).filter(([, v]) => v.trim() !== "");
  const docErrors: Record<string, string> = {};
  for (const [k, v] of Object.entries(errors)) {
    const m = /^allocations\.(\d+)\./.exec(k);
    if (m && sent[Number(m[1])]) docErrors[sent[Number(m[1])][0]] = v;
  }
  const general = formError(save.error, [...FORM_FIELDS, ...Object.keys(errors).filter((k) => k.startsWith("allocations."))]);
  const stale = save.error instanceof ApiError && save.error.code === "stale";

  // Unsaved work is kept when the working context changes, and asked about before leaving.
  const guard = useTrackedChanges(body, save.isSuccess);
  // Nothing is sent while the branch still has to be chosen, or may no longer be used.
  const submit = (approve: boolean) => {
    if (!payment && !identity.ready) return;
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
      {!payment && <RequestIdentityAlert error={identity.error} onRetry={identity.retry} />}
      {stale ? (
        <Alert tone="error" title="Someone else saved this after you opened it">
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

      {!payment && (
        <Segmented<PaymentKind>
          label="Type"
          value={kind}
          onChange={(k) => router.replace(href(`finance/payments/new?kind=${k}`))}
          options={[
            { value: "receipt", label: "Receipt from a customer" },
            { value: "payment", label: "Payment to a supplier" },
          ]}
        />
      )}

      <Card>
        <CardHeader
          title={kind === "receipt" ? "Money received" : "Money paid"}
          description={`Approval gives it the branch's next ${kind === "receipt" ? "RV" : "PV"} number and posts it to the ledger.`}
        />
        <CardBody className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
          <Field label="Branch" htmlFor="pv-branch" error={errors.branchId} hint={refusedText(first.refused && !branchId, company, workingBranch) ?? "It settles this branch's invoices and bills."}>
            <Select id="pv-branch" required value={branchId} aria-invalid={!!errors.branchId} onChange={(e) => setBranchId(e.target.value)}>
              {branches.length === 0 && <option value="">No branch available</option>}
              {branches.length > 0 && !branchId && <option value="">Choose a branch</option>}
              {branches.map((b) => (
                <option key={b.id} value={b.id}>
                  {b.name}
                </option>
              ))}
            </Select>
          </Field>
          <div className="md:col-span-1 xl:col-span-2">
            <Field label={kind === "receipt" ? "Customer" : "Supplier"} htmlFor="pv-party" error={errors.partyId}>
              {party ? (
                <span className="flex h-10 items-center justify-between gap-1 rounded-md border bg-muted/40 pl-3 pr-1 text-sm">
                  <span className="truncate font-medium">{party.name}</span>
                  <Button type="button" variant="ghost" size="icon-sm" aria-label={`Change the ${party_}`} onClick={() => setParty(null)}>
                    <X />
                  </Button>
                </span>
              ) : (
                <Lookup<Party>
                  module="finance"
                  id="pv-party"
                  ariaLabel={kind === "receipt" ? "Customer" : "Supplier"}
                  invalid={!!errors.partyId}
                  placeholder={`Search the ${party_} by name, code or GSTIN…`}
                  path={(q) => `payments/parties?type=${party_}&q=${encodeURIComponent(q)}`}
                  onPick={(p) => setParty({ id: p.id, name: p.name })}
                  render={(p) => (
                    <div className={cn(!p.active && "text-muted-foreground")}>
                      <div className="font-medium">
                        {p.name}
                        {!p.active && " (inactive)"}
                      </div>
                      <div className="text-[0.75rem] text-muted-foreground">
                        {p.code}
                        {p.gstin && ` · ${p.gstin}`}
                      </div>
                    </div>
                  )}
                />
              )}
            </Field>
          </div>
          <Field
            label="Date"
            htmlFor="pv-date"
            error={errors.date}
            hint={
              future
                ? "In the future: it can be saved, but approved only on that day."
                : kind === "receipt"
                  ? "The day the money came in."
                  : "The day the money went out."
            }
          >
            <Input id="pv-date" type="date" required min={yearDates.min} max={yearEnd} value={date} aria-invalid={!!errors.date} onChange={(e) => setDate(e.target.value)} />
          </Field>
          <Field
            label="Amount (₹)"
            htmlFor="pv-amount"
            error={errors.amount}
            hint={withTDS ? "What it settles with the supplier, TDS included." : undefined}
          >
            <Input
              id="pv-amount"
              required
              inputMode="decimal"
              className="text-right tabular-nums"
              placeholder="0.00"
              value={total}
              aria-invalid={!!errors.amount || totalPaise === null}
              onChange={(e) => setTotal(e.target.value)}
              onBlur={() => {
                const v = parseFixed(total, 2);
                if (v !== null) setTotal(formatFixed(v, 2));
              }}
            />
          </Field>
          <Field label={kind === "receipt" ? "Received into" : "Paid from"} htmlFor="pv-account" error={errors.accountId}>
            <Select id="pv-account" required value={accountId} aria-invalid={!!errors.accountId} onChange={(e) => setAccountId(e.target.value)}>
              {options.accounts
                .filter((a) => !a.ownerBranchId || a.ownerBranchId === branchId)
                .map((a) => (
                <option key={a.id} value={a.id}>
                  {a.code} {a.name}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="Mode" htmlFor="pv-mode" error={errors.mode}>
            <Select
              id="pv-mode"
              value={mode}
              onChange={(e) => {
                const m = e.target.value as PaymentMode;
                setMode(m);
                const cash = options.accounts.find((a) => a.cash);
                if (m === "cash" && cash) setAccountId(cash.id);
                else if (m !== "cash" && accountId === cash?.id && bank) setAccountId(bank.id);
              }}
            >
              {options.modes.map((m) => (
                <option key={m.value} value={m.value}>
                  {m.label}
                </option>
              ))}
            </Select>
          </Field>
          {mode !== "cash" && (
            <>
              <Field
                label={mode === "cheque" ? "Cheque number" : mode === "card" ? "Card slip or last digits" : "UTR or transaction ID"}
                htmlFor="pv-inst"
                error={errors.instrumentNo}
              >
                <Input
                  id="pv-inst"
                  maxLength={40}
                  required={mode === "cheque"}
                  value={instrumentNo}
                  aria-invalid={!!errors.instrumentNo}
                  onChange={(e) => setInstrumentNo(e.target.value)}
                />
              </Field>
              <Field
                label={mode === "cheque" ? "Cheque date" : "Transaction date"}
                htmlFor="pv-inst-date"
                error={errors.instrumentDate}
                hint="If it differs from the date above."
              >
                <Input
                  id="pv-inst-date"
                  type="date"
                  value={instrumentDate}
                  aria-invalid={!!errors.instrumentDate}
                  onChange={(e) => setInstrumentDate(e.target.value)}
                />
              </Field>
            </>
          )}
          <Field
            label="Reference"
            htmlFor="pv-ref"
            error={errors.reference}
            hint={kind === "receipt" ? "The customer's advice number." : "Your payment advice number."}
          >
            <Input id="pv-ref" maxLength={40} value={reference} aria-invalid={!!errors.reference} onChange={(e) => setReference(e.target.value)} />
          </Field>
          <div className="md:col-span-2 xl:col-span-4">
            <Field label="Narration" htmlFor="pv-narration" error={errors.narration} hint="Optional. Printed and added to the ledger entry.">
              <Textarea
                id="pv-narration"
                rows={2}
                maxLength={300}
                value={narration}
                aria-invalid={!!errors.narration}
                onChange={(e) => setNarration(e.target.value)}
              />
            </Field>
          </div>
        </CardBody>
      </Card>

      {kind === "payment" && (
        <Card>
          <CardHeader
            title="Tax deducted at source"
            description="When TDS applies, the amount above is what the payment settles with the supplier; the tax is kept back and owed to the government, and only the rest leaves the account."
          />
          <CardBody className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
            <Field
              label="TDS"
              htmlFor="pv-tds-section"
              error={errors.tdsSection}
              hint={dated.problem ?? (section ? `${section.reference} of the Income-tax Act, 2025. Applies above ${dated.rule?.threshold || section.threshold}.${dated.rule ? ` Dated reference: ${dated.rule.rate}% from ${dated.rule.effectiveFrom} (${dated.rule.source}).` : ""}` : "Leave as none when no tax is deducted.")}
            >
              <Select
                id="pv-tds-section"
                value={tdsSection}
                aria-invalid={!!errors.tdsSection}
                onChange={(e) => {
                  const code = e.target.value;
                  setTdsSection(code);
                  setTdsRate(tdsRule(options.taxRules, code, date).rule?.rate ?? options.tdsSections.find((t) => t.code === code)?.rate ?? "");
                  setTdsAmount("");
                }}
              >
                <option value="">None</option>
                {options.tdsSections.map((t) => (
                  <option key={t.code} value={t.code}>
                    {t.label}
                  </option>
                ))}
              </Select>
            </Field>
            {withTDS && (
              <>
                <Field label="Rate (%)" htmlFor="pv-tds-rate" error={errors.tdsRate} hint="20% when the supplier has given no PAN.">
                  <Input
                    id="pv-tds-rate"
                    inputMode="decimal"
                    className="text-right tabular-nums"
                    value={tdsRate}
                    aria-invalid={!!errors.tdsRate || (tdsRate !== "" && ratePct === null)}
                    onChange={(e) => {
                      setTdsRate(e.target.value);
                      setTdsAmount("");
                    }}
                  />
                </Field>
                <Field label="Worked out on (₹)" htmlFor="pv-tds-base" error={errors.tdsBase} hint="The bills' value before GST. Blank: the whole amount.">
                  <Input
                    id="pv-tds-base"
                    inputMode="decimal"
                    className="text-right tabular-nums"
                    placeholder={total || "0.00"}
                    value={tdsBase}
                    aria-invalid={!!errors.tdsBase || (tdsBase !== "" && amount(tdsBase) === null)}
                    onChange={(e) => {
                      setTdsBase(e.target.value);
                      setTdsAmount("");
                    }}
                  />
                </Field>
                <Field label="TDS (₹)" htmlFor="pv-tds-amount" error={errors.tdsAmount} hint="Worked out and rounded to the rupee; change it if needed.">
                  <Input
                    id="pv-tds-amount"
                    inputMode="decimal"
                    className="text-right tabular-nums"
                    placeholder={suggested === null ? "0.00" : formatFixed(suggested, 2)}
                    value={tdsAmount}
                    aria-invalid={!!errors.tdsAmount || (tdsAmount !== "" && amount(tdsAmount) === null)}
                    onChange={(e) => setTdsAmount(e.target.value)}
                  />
                </Field>
              </>
            )}
          </CardBody>
        </Card>
      )}

      <Card>
        <CardHeader
          title={kind === "receipt" ? "Invoices it settles" : "Bills it settles"}
          description={`Approved ${kind === "receipt" ? "invoices" : "bills"} of this ${party_} at this branch with money still owed, oldest due first. What you do not allocate stays on account as an advance.`}
        />
        {errors.allocations && <p className="px-5 pt-2 text-[0.8125rem] text-destructive">{errors.allocations}</p>}
        {!party ? (
          <p className="px-5 py-6 text-sm text-muted-foreground">Choose the {party_} to see what is owed.</p>
        ) : docs.isLoading ? (
          <div className="space-y-2 p-5">
            <Skeleton className="h-8" />
            <Skeleton className="h-8" />
          </div>
        ) : docs.error ? (
          <Alert tone="error" className="m-5">
            {errorMessage(docs.error)}
          </Alert>
        ) : (
          docs.data && (
            <AllocationTable
              kind={kind}
              docs={docs.data}
              allocs={allocs}
              errors={docErrors}
              total={totalPaise}
              today={options.today}
              onChange={setAllocs}
              onUseTotal={(v) => setTotal(formatFixed(v, 2))}
            />
          )
        )}
      </Card>

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
        <p className="text-[0.8125rem] text-muted-foreground">
          {kind === "receipt"
            ? "Approval debits the account the money went into and credits Trade receivables for the customer, by the whole amount."
            : withTDS
              ? "Approval debits Trade payables for the supplier by the whole amount, credits TDS payable with the tax kept back and the account the money came from with the rest."
              : "Approval debits Trade payables for the supplier and credits the account the money came from, by the whole amount."}{" "}
          A draft does not change the books or what is owed on the {kind === "receipt" ? "invoices" : "bills"}.
        </p>
        <Card>
          <CardBody className="space-y-2 text-sm">
            <div className="flex justify-between">
              <span>Amount</span>
              <span className="tabular-nums">{totalPaise === null ? "—" : rupees(totalPaise)}</span>
            </div>
            <div className="flex justify-between">
              <span>Allocated</span>
              <span className="tabular-nums">{rupees(allocated)}</span>
            </div>
            <div className="flex items-baseline justify-between border-t pt-3">
              <span className="font-semibold">On account</span>
              <span className={cn("text-xl font-semibold tabular-nums", onAccount < ZERO && "text-destructive")}>{rupees(onAccount)}</span>
            </div>
            {withTDS && (
              <>
                <div className="flex justify-between">
                  <span>TDS kept back</span>
                  <span className="tabular-nums">{tdsPaise === null ? "—" : rupees(tdsPaise)}</span>
                </div>
                <div className="flex justify-between">
                  <span>Paid to the supplier</span>
                  <span className="tabular-nums">{tdsPaise === null || totalPaise === null ? "—" : rupees(totalPaise - tdsPaise)}</span>
                </div>
              </>
            )}
            {onAccount < ZERO && <p className="text-[0.75rem] text-destructive">More is allocated than the amount.</p>}
            {onAccount > ZERO && !!party && (
              <p className="text-[0.75rem] text-muted-foreground">
                Kept as an advance {kind === "receipt" ? "from" : "to"} {party.name}.
              </p>
            )}
            {badAlloc && <p className="text-[0.75rem] text-destructive">Some amounts are not valid: use up to 2 decimals.</p>}
          </CardBody>
        </Card>
      </div>

      <div className="sticky bottom-4 z-20">
        <Card className="flex flex-wrap items-center justify-end gap-2 px-4 py-3 shadow-lg">
          <span className="mr-auto text-[0.8125rem] text-muted-foreground">
            {payment ? `Draft · saved by ${payment.updatedBy ?? payment.createdBy}` : "Not saved yet"}
            {!canApprove && " · someone who can approve will post it"}
          </span>
          <Link href={href(payment ? `finance/payments/${payment.id}` : "finance/payments")} className={buttonClass("ghost")}>
            Cancel
          </Link>
          <Button type="submit" variant={canApprove ? "outline" : "primary"} disabled={branchGuard.blocked || (!payment && !identity.ready)} loading={save.isPending && save.variables === false}>
            Save draft
          </Button>
          {canApprove && (
            <Button type="button" loading={save.isPending && save.variables === true} disabled={save.isPending || future || branchGuard.blocked || (!payment && !identity.ready)} onClick={() => submit(true)}>
              Save and approve
            </Button>
          )}
        </Card>
      </div>
    </form>
  );
}

/** The open invoices or bills with an amount to settle on each. */
export function AllocationTable({
  kind,
  docs,
  allocs,
  errors,
  total,
  today,
  onChange,
  onUseTotal,
}: {
  kind: PaymentKind;
  docs: OpenDocuments;
  allocs: Record<string, string>;
  errors: Record<string, string>;
  /** The payment's amount in paise; null while not a valid amount. */
  total: bigint | null;
  today: string;
  onChange: (allocs: Record<string, string>) => void;
  /** Offered when nothing has been typed as the amount: sets it to what is allocated. */
  onUseTotal?: (paise: bigint) => void;
}) {
  const noun = kind === "receipt" ? "invoice" : "bill";
  const balance = parseFixed(docs.balance, 2) ?? ZERO;
  const owed = (d: OpenDocument) => parseFixed(d.outstanding, 2) ?? ZERO;
  const allocated = Object.values(allocs).reduce((t, v) => t + (amount(v) ?? ZERO), ZERO);
  const outstanding = docs.items.reduce((t, d) => t + owed(d), ZERO);

  /** Fills from the oldest due, up to the amount. */
  const fillOldest = () => {
    let left = total ?? ZERO;
    const map: Record<string, string> = {};
    for (const d of docs.items) {
      if (left <= ZERO) break;
      const take = owed(d) < left ? owed(d) : left;
      if (take > ZERO) map[d.id] = formatFixed(take, 2);
      left -= take;
    }
    onChange(map);
  };

  if (docs.items.length === 0) {
    return (
      <div className="px-5 py-6 text-sm text-muted-foreground">
        Nothing is owed on approved {noun}s here.{" "}
        {balance < ZERO
          ? `There is already an advance of ${rupees(-balance)} on account.`
          : balance > ZERO
            ? `The balance of ${rupees(balance)} comes from other entries, such as journal vouchers.`
            : ""}{" "}
        The whole amount will be kept on account.
      </div>
    );
  }

  return (
    <>
      <div className="flex flex-wrap items-center gap-x-6 gap-y-2 px-5 pt-3 text-[0.8125rem]">
        <span>
          <span className="text-muted-foreground">{kind === "receipt" ? "Customer owes at this branch" : "Owed to the supplier at this branch"}: </span>
          <span className="font-semibold tabular-nums">{balance < ZERO ? `${rupees(-balance)} advance` : rupees(balance)}</span>
        </span>
        <span className="ml-auto flex flex-wrap gap-2">
          {total !== null && total > ZERO && (
            <Button type="button" variant="outline" size="sm" onClick={fillOldest}>
              Settle oldest first
            </Button>
          )}
          {(total === null || total === ZERO) && onUseTotal && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                onChange(Object.fromEntries(docs.items.map((d) => [d.id, d.outstanding])));
                onUseTotal(outstanding);
              }}
            >
              Settle all in full ({rupees(outstanding)})
            </Button>
          )}
          {allocated > ZERO && (
            <Button type="button" variant="ghost" size="sm" onClick={() => onChange({})}>
              Clear
            </Button>
          )}
        </span>
      </div>
      <div className="overflow-x-auto px-2 pb-2 pt-2">
        <table className="w-full min-w-[46rem] text-sm">
          <thead className="text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
            <tr>
              <th className="px-3 py-2 font-medium">{kind === "receipt" ? "Invoice" : "Bill"}</th>
              <th className="px-2 py-2 font-medium">Due</th>
              <th className="px-2 py-2 text-right font-medium">Total</th>
              <th className="px-2 py-2 text-right font-medium">Still owed</th>
              <th className="w-44 px-2 py-2 text-right font-medium">Settle now</th>
            </tr>
          </thead>
          <tbody>
            {docs.items.map((d) => {
              const v = allocs[d.id] ?? "";
              const err = errors[d.id];
              const overdue = d.dueDate < today;
              return (
                <tr key={d.id} className="border-t align-top">
                  <td className="px-3 py-2.5">
                    <span className="font-medium">{d.number}</span>
                    <div className="text-[0.75rem] text-muted-foreground">
                      {formatDate(d.date)}
                      {d.partyRef && ` · their no. ${d.partyRef}`}
                    </div>
                  </td>
                  <td className={cn("whitespace-nowrap px-2 py-2.5 tabular-nums", overdue && "text-destructive")}>
                    {formatDate(d.dueDate)}
                    {overdue && <div className="text-[0.75rem]">Overdue</div>}
                  </td>
                  <td className="px-2 py-2.5 text-right tabular-nums">{formatAmount(d.total)}</td>
                  <td className="px-2 py-2.5 text-right tabular-nums">{formatAmount(d.outstanding)}</td>
                  <td className="px-2 py-1.5">
                    <div className="flex items-center gap-1">
                      <Input
                        aria-label={`Settle on ${d.number}`}
                        className="h-9 px-2 text-right text-[0.8125rem] tabular-nums"
                        inputMode="decimal"
                        placeholder="0.00"
                        value={v}
                        aria-invalid={!!err || amount(v) === null}
                        onChange={(e) => onChange({ ...allocs, [d.id]: e.target.value })}
                        onBlur={() => {
                          const p = parseFixed(v, 2);
                          if (p !== null) onChange({ ...allocs, [d.id]: p === ZERO ? "" : formatFixed(p, 2) });
                        }}
                      />
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        className="px-2 text-[0.75rem]"
                        title="Settle in full"
                        disabled={v === d.outstanding || !isPositive(d.outstanding)}
                        onClick={() => onChange({ ...allocs, [d.id]: d.outstanding })}
                      >
                        Full
                      </Button>
                    </div>
                    {err && <p className="mt-1 text-[0.75rem] leading-tight text-destructive">{err}</p>}
                  </td>
                </tr>
              );
            })}
          </tbody>
          <tfoot>
            <tr className="border-t font-semibold">
              <td colSpan={3} className="px-3 py-2 text-right">
                Total
              </td>
              <td className="px-2 py-2 text-right tabular-nums">{formatAmount(outstanding)}</td>
              <td className="px-2 py-2 pr-14 text-right tabular-nums">{formatAmount(allocated)}</td>
            </tr>
          </tfoot>
        </table>
      </div>
    </>
  );
}

export function PaymentEditRoute() {
  const { paymentId } = useParams<{ paymentId: string }>();
  return <PaymentFormView key={paymentId} paymentId={paymentId} />;
}
