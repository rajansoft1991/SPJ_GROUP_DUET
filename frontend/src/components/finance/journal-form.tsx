"use client";

import Link from "next/link";
import { useParams, useRouter, useSearchParams } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Plus, RotateCw, Trash2, X } from "lucide-react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import { can } from "@/lib/permissions";
import {
  formatAmount,
  formatFixed,
  NATURE_LABEL,
  parseFixed,
  rupees,
  useFinance,
  useFinanceCall,
  type AccountOption,
  type Journal,
  type JournalOptions,
  type Nature,
  type Party,
  type PaymentsResponse,
  type VoucherType,
} from "@/lib/finance";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Select, Textarea } from "@/components/ui/controls";
import { Alert, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { useTrackedChanges } from "@/lib/unsaved";
import { refusedText, startBranch, useBranchGuard, useKeepOpen, withOwnBranch } from "@/lib/form-context";
import { formYearDates, workingYearBounds, workingFiscalYear, loadFiscalYear } from "@/lib/fiscal-year";
import { KeepOpen } from "@/components/documents/shared";
import { RequestIdentityAlert } from "@/components/documents/request-identity-alert";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";
import { PageHeader } from "@/components/shell/page-header";
import { fieldErrors, FinancePage, formError, Loaded, Lookup } from "./shared";

/** New journal voucher, or a draft to edit. */
export function JournalFormView({ entryId }: { entryId?: string }) {
  const params = useSearchParams();
  const voucherType: VoucherType = entryId ? "JV" : (TYPE_PARAM[params.get("type") ?? ""] ?? "JV");
  const { perms, href } = useCompany();
  // The form keeps its own branch, so nothing here follows the working branch: changing it in the
  // top bar never reloads, unmounts or replaces an open entry (docs/OPERATIONAL_VIEWS.md).
  const entry = useFinance<Journal>(`journals/${entryId}`, { enabled: !!entryId, anyBranch: true });
  const canStart = useKeepOpen(entryId ? true : can(perms, "finance.journal", "CREATE"));
  const options = useFinance<JournalOptions>("journals/options", { enabled: canStart, anyBranch: true });
  const kind = VOUCHER_NAME[entry.data?.voucherType ?? voucherType];
  const title = entryId ? `Edit draft ${kind}` : `New ${kind} voucher`;

  return (
    <FinancePage resource="finance.journal" title={title} bare entry>
      <PageHeader
        title={title}
        crumbs={[
          { label: "Finance" },
          { label: "Journal entries", href: href("finance/journals") },
          ...(entryId ? [{ label: "Draft", href: href(`finance/journals/${entryId}`) }, { label: "Edit" }] : [{ label: "New" }]),
        ]}
      />
      {!canStart ? (
        <Alert tone="error" title={`You cannot make ${kind} vouchers here`}>
          Your roles do not include creating journal entries at any branch of this company.
        </Alert>
      ) : entryId ? (
        <Loaded query={entry} rows={8}>
          {(d) => (
            <KeepOpen
              open={d.can.edit}
              closed={
                <Alert tone="error" title="This entry cannot be edited">
                  {d.source !== "manual"
                    ? "It was posted by a document; change or cancel that document instead."
                    : d.status === "draft"
                      ? `Your roles do not include editing journal entries at ${d.branch.name}.`
                      : "Only drafts can be edited. An approved journal can be cancelled and made again."}{" "}
                  <Link href={href(`finance/journals/${d.id}`)} className="text-primary hover:underline">
                    Open it
                  </Link>
                </Alert>
              }
            >
              <Loaded query={options} rows={8}>
                {(o) => <JournalForm key={d.version} options={o} entry={d} onReload={() => entry.refetch()} />}
              </Loaded>
            </KeepOpen>
          )}
        </Loaded>
      ) : (
        <Loaded query={options} rows={8}>
          {(o) => <JournalForm key={voucherType} options={o} voucherType={voucherType} />}
        </Loaded>
      )}
    </FinancePage>
  );
}

type LineDraft = {
  key: string;
  accountId: string;
  party: { id: string; name: string } | null;
  debit: string;
  credit: string;
  narration: string;
};

/** The journal form's ?type= values. */
const TYPE_PARAM: Record<string, VoucherType> = { contra: "CT", refund: "RF" };
const VOUCHER_NAME: Record<VoucherType, string> = { JV: "journal", CT: "contra", RF: "refund" };
const VOUCHER_LABEL: Record<VoucherType, string> = { JV: "Journal", CT: "Contra", RF: "Refund" };

let lineSeq = 0;
const newKey = () => `j${++lineSeq}`;
const blank = (): LineDraft => ({ key: newKey(), accountId: "", party: null, debit: "", credit: "", narration: "" });

const FORM_FIELDS = ["branchId", "date", "narration", "reference", "lines", "refundOf"];
const NATURES: Nature[] = ["asset", "liability", "equity", "income", "expense"];
const ZERO = BigInt(0);

function JournalForm({
  options,
  entry,
  onReload,
  voucherType = "JV",
}: {
  options: JournalOptions;
  entry?: Journal;
  onReload?: () => void;
  voucherType?: VoucherType;
}) {
  const vtype = entry?.voucherType ?? voucherType;
  const contra = vtype === "CT";
  const refund = vtype === "RF";
  // A contra moves money only between cash and bank accounts; a refund between cash or bank and a
  // customer or supplier.
  const choices = contra
    ? options.accounts.filter((a) => a.group === "cash_bank")
    : refund
      ? options.accounts.filter((a) => a.group === "cash_bank" || !!a.partyType)
      : options.accounts;
  const { perms, branchId: workingBranch, pending, company, companyId, href } = useCompany();
  const router = useRouter();
  const { call, refresh } = useFinanceCall({ anyBranch: true });
  const allowed = options.branches.filter((b) => (entry ? b.canEdit : b.canCreate));
  // Never moves to another branch by itself (docs/OPERATIONAL_VIEWS.md, context resolution).
  const [start] = useState(() => (entry ? { branchId: entry.branch.id, refused: false } : startBranch(allowed, workingBranch, pending)));
  const [branchId, setBranchId] = useState(start.branchId);
  const [companyCommon, setCompanyCommon] = useState(!!entry?.companyCommon);
  // The entry's own branch stays listed when the user may no longer use it, with the reason.
  const branches = withOwnBranch(allowed, options.branches, branchId, company);
  const branchGuard = useBranchGuard("finance.journal", branchId, !!entry, options.branches, true);
  const yearDates = formYearDates(companyId, options.today, company.fiscalYearStart);
  const yearEnd = workingYearBounds(workingFiscalYear() ?? loadFiscalYear(companyId) ?? "", company.fiscalYearStart)?.max ?? yearDates.max;
  const [date, setDate] = useState(entry?.date ?? yearDates.max);
  const [narration, setNarration] = useState(entry?.narration ?? "");
  const [reference, setReference] = useState(entry?.reference ?? "");
  const [lines, setLines] = useState<LineDraft[]>(() =>
    entry
      ? entry.lines.map((l) => ({
          key: newKey(),
          accountId: l.account.id,
          party: l.party ? { id: l.party.id, name: l.party.name } : null,
          debit: /[1-9]/.test(l.debit) ? l.debit : "",
          credit: /[1-9]/.test(l.credit) ? l.credit : "",
          narration: l.narration,
        }))
      : [blank(), blank()],
  );
  const identity = useRequestIdentity();
  const accounts = new Map(options.accounts.map((a) => [a.id, a]));
  // The advance a refund pays back, chosen from the party's approved receipts (customer) or
  // payments (supplier) that still have money not set against bills (DUET-FIX 03).
  const [refundOf, setRefundOf] = useState(entry?.refundOf?.id ?? "");
  const refundParty = refund
    ? lines.map((l) => ({ l, a: accounts.get(l.accountId) })).find(({ l, a }) => !!a?.partyType && !!l.party)
    : undefined;
  const advanceKind = refundParty?.a?.partyType === "supplier" ? "payment" : "receipt";
  const advances = useFinance<PaymentsResponse>(
    `payments?kind=${advanceKind}&status=posted&party=${refundParty?.l.party?.id ?? ""}&pageSize=50`,
    { enabled: !!refundParty, anyBranch: true },
  );
  const advanceChoices = (advances.data?.items ?? []).filter((p) => /[1-9]/.test(p.unallocated) && !p.unallocated.startsWith("-"));
  const canApprove = companyCommon ? options.companyWide : !!branchId && can(perms, "finance.journal", "APPROVE", branchId);
  const future = date > options.today;

  const setLine = (key: string, patch: Partial<LineDraft>) => setLines((ls) => ls.map((l) => (l.key === key ? { ...l, ...patch } : l)));
  const amount = (s: string) => (s.trim() === "" ? ZERO : parseFixed(s, 2));
  const debits = lines.reduce((t, l) => t + (amount(l.debit) ?? ZERO), ZERO);
  const credits = lines.reduce((t, l) => t + (amount(l.credit) ?? ZERO), ZERO);
  const difference = debits - credits;
  const badAmount = lines.some((l) => amount(l.debit) === null || amount(l.credit) === null);

  /** Fills the empty side of a line with what balances the entry. */
  const balanceLine = (l: LineDraft) => {
    const others = lines.filter((x) => x.key !== l.key);
    const dr = others.reduce((t, x) => t + (amount(x.debit) ?? ZERO), ZERO);
    const cr = others.reduce((t, x) => t + (amount(x.credit) ?? ZERO), ZERO);
    const gap = dr - cr;
    if (gap > ZERO) setLine(l.key, { credit: formatFixed(gap, 2), debit: "" });
    else if (gap < ZERO) setLine(l.key, { debit: formatFixed(-gap, 2), credit: "" });
  };

  // What would be saved: sent on save, and compared to find unsaved work.
  const body = {
    voucherType: vtype,
    branchId: companyCommon && !options.headOffice ? null : branchId || null,
    companyCommon,
    date,
    narration,
    reference,
    version: entry?.version ?? 0,
    refundOf: refund && refundParty && refundOf ? refundOf : null,
    lines: lines.map((l) => ({
      accountId: l.accountId || null,
      partyId: accounts.get(l.accountId)?.partyType ? (l.party?.id ?? null) : null,
      debit: l.debit,
      credit: l.credit,
      narration: l.narration,
    })),
  };

  const save = useMutation({
    mutationFn: async (approve: boolean) => {
      assertRequestIdentity(!entry, identity.key);
      const { id } = entry
        ? await call<{ id: string }>(`journals/${entry.id}`, "PUT", body)
        : await call<{ id: string }>("journals", "POST", body, { "Idempotency-Key": identity.key });
      if (!approve) return { id, number: null, approveError: null };
      try {
        const { number } = await call<{ number: string }>(`journals/${id}/approve`, "POST");
        return { id, number, approveError: null };
      } catch (e) {
        return { id, number: null, approveError: e };
      }
    },
    onSuccess: ({ id, number, approveError }) => {
      refresh();
      if (approveError) toast.error(`Saved as a draft, but not approved: ${errorMessage(approveError)}`);
      else toast.success(number ? `${VOUCHER_LABEL[vtype]} ${number} approved and posted.` : "Draft saved.");
      router.push(href(`finance/journals/${id}`));
    },
  });

  const errors = fieldErrors(save.error);
  const general = formError(save.error, [...FORM_FIELDS, ...Object.keys(errors).filter((k) => k.startsWith("lines."))]);
  const stale = save.error instanceof ApiError && save.error.code === "stale";
  const lineError = (i: number, f: string) => errors[`lines.${i}.${f}`];

  // Unsaved work is kept when the working context changes, and asked about before leaving.
  const guard = useTrackedChanges(body, save.isSuccess);
  // Nothing is sent while the branch still has to be chosen, or may no longer be used.
  const submit = (approve: boolean) => {
    if (!entry && !identity.ready) return;
    if ((companyCommon || !branchGuard.blocked) && !save.isPending) save.mutate(approve);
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
      {!entry && <RequestIdentityAlert error={identity.error} onRetry={identity.retry} />}
      {stale ? (
        <Alert tone="error" title="Someone else saved this journal after you opened it">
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
          title="Voucher"
          description={
            contra
              ? "Money moved between this branch's cash and bank accounts. Approval gives it the branch's next CT number."
              : refund
                ? "Money paid back to a customer, or received back from a supplier. Approval gives it the branch's next RF number."
                : "Every line is booked in the books of this branch. Approval gives it the branch's next JV number."
          }
        />
        <CardBody className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
          {options.companyWide && !contra && !refund && (
            <label className="flex items-start gap-2 text-sm md:col-span-2 xl:col-span-4">
              <input
                type="checkbox"
                className="mt-1"
                checked={companyCommon}
                onChange={(e) => {
                  const on = e.target.checked;
                  setCompanyCommon(on);
                  if (on && options.headOffice) setBranchId(options.headOffice.id);
                  if (on && !options.headOffice) setBranchId("");
                }}
              />
              <span>
                Company common expense
                <span className="block text-[0.8125rem] text-muted-foreground">
                  {options.headOffice
                    ? `Booked once at ${options.headOffice.name}. No business type is assigned.`
                    : "This company has no Head Office. The expense is booked at company level. No branch is used as a stand-in."}
                </span>
              </span>
            </label>
          )}
          <Field label="Branch" htmlFor="jv-branch" error={errors.branchId} hint={refusedText(start.refused && !branchId, company, workingBranch)}>
            <Select
              id="jv-branch"
              required={!companyCommon || !!options.headOffice}
              disabled={companyCommon}
              value={companyCommon && options.headOffice ? options.headOffice.id : branchId}
              aria-invalid={!!errors.branchId}
              onChange={(e) => setBranchId(e.target.value)}
            >
              {companyCommon && !options.headOffice && <option value="">Company level</option>}
              {branches.length === 0 && !companyCommon && <option value="">No branch available</option>}
              {branches.length > 0 && !branchId && !companyCommon && <option value="">Choose a branch</option>}
              {branches.map((b) => (
                <option key={b.id} value={b.id}>
                  {b.name}
                </option>
              ))}
            </Select>
          </Field>
          <Field
            label="Date"
            htmlFor="jv-date"
            error={errors.date}
            hint={future ? "In the future: it can be saved, but approved only on that day." : "The day the books record it."}
          >
            <Input id="jv-date" type="date" required min={yearDates.min} max={yearEnd} value={date} aria-invalid={!!errors.date} onChange={(e) => setDate(e.target.value)} />
          </Field>
          <Field label="Reference" htmlFor="jv-ref" error={errors.reference} hint="Bill, receipt or agreement number.">
            <Input id="jv-ref" maxLength={40} value={reference} aria-invalid={!!errors.reference} onChange={(e) => setReference(e.target.value)} />
          </Field>
          {refund && (
            <Field
              label="Advance paid back"
              htmlFor="rf-advance"
              error={errors.refundOf}
              hint={
                refundParty
                  ? `Optional. An approved ${advanceKind} of ${refundParty.l.party?.name} with money not set against bills.`
                  : "Choose the customer or supplier on a line first."
              }
            >
              <Select id="rf-advance" value={refundOf} disabled={!refundParty} aria-invalid={!!errors.refundOf} onChange={(e) => setRefundOf(e.target.value)}>
                <option value="">None</option>
                {advanceChoices.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.number} · {p.date} · {rupees(p.unallocated)} left
                  </option>
                ))}
                {refundOf && !advanceChoices.some((p) => p.id === refundOf) && <option value={refundOf}>{entry?.refundOf?.name ?? "Chosen advance"}</option>}
              </Select>
            </Field>
          )}
          <div className="md:col-span-2 xl:col-span-4">
            <Field label="Narration" htmlFor="jv-narration" error={errors.narration} hint="What this entry is for. Printed on the voucher.">
              <Textarea
                id="jv-narration"
                required
                rows={2}
                maxLength={500}
                value={narration}
                aria-invalid={!!errors.narration}
                onChange={(e) => setNarration(e.target.value)}
              />
            </Field>
          </div>
        </CardBody>
      </Card>

      <Card className="overflow-visible">
        <CardHeader
          title="Lines"
          description={
            contra
              ? "Debit the cash or bank account the money goes to, and credit the one it comes from. Only cash and bank accounts are listed."
              : refund
                ? "A refund to a customer debits the customer and credits cash or bank; a refund from a supplier debits cash or bank and credits the supplier. Only cash, bank, customer and supplier accounts are listed."
                : "Each line debits or credits one account. Debits must equal credits. Trade receivables and payables lines name the customer or supplier."
          }
        />
        {errors.lines && <p className="px-5 pt-2 text-[0.8125rem] text-destructive">{errors.lines}</p>}
        <div className="overflow-x-auto px-2 pb-2 pt-3">
          <table className="w-full min-w-[52rem] text-sm">
            <thead className="text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="w-8 px-2 py-2 font-medium">#</th>
                <th className="px-2 py-2 font-medium">Account</th>
                <th className="w-36 px-2 py-2 text-right font-medium">Debit</th>
                <th className="w-36 px-2 py-2 text-right font-medium">Credit</th>
                <th className="w-10 px-1 py-2">
                  <span className="sr-only">Remove</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {lines.map((l, i) => {
                const acc = accounts.get(l.accountId);
                const cell = "h-9 px-2 text-[0.8125rem] text-right tabular-nums";
                return (
                  <tr key={l.key} className="border-t align-top">
                    <td className="px-2 py-3 text-muted-foreground tabular-nums">{i + 1}</td>
                    <td className="space-y-1.5 px-2 py-1.5">
                      <AccountSelect
                        id={`jv-acc-${l.key}`}
                        label={`Line ${i + 1} account`}
                        accounts={choices}
                        value={l.accountId}
                        invalid={!!lineError(i, "accountId")}
                        onChange={(id) => setLine(l.key, { accountId: id, party: accounts.get(id)?.partyType === acc?.partyType ? l.party : null })}
                      />
                      {acc?.partyType &&
                        (l.party ? (
                          <span className="inline-flex h-8 items-center gap-1 rounded-md border bg-muted/40 pl-2.5 pr-1 text-[0.8125rem]">
                            <span className="text-muted-foreground">{acc.partyType === "customer" ? "Customer:" : "Supplier:"}</span> {l.party.name}
                            <Button type="button" variant="ghost" size="icon-sm" aria-label={`Change the ${acc.partyType} on line ${i + 1}`} onClick={() => setLine(l.key, { party: null })}>
                              <X />
                            </Button>
                          </span>
                        ) : (
                          <Lookup<Party>
                            module="finance"
                            id={`jv-party-${l.key}`}
                            ariaLabel={`Line ${i + 1} ${acc.partyType}`}
                            className="h-8 text-[0.8125rem]"
                            invalid={!!lineError(i, "partyId")}
                            placeholder={`Search the ${acc.partyType} by name, code or GSTIN…`}
                            path={(q) => `journals/parties?type=${acc.partyType}&q=${encodeURIComponent(q)}`}
                            onPick={(p) => setLine(l.key, { party: { id: p.id, name: p.name } })}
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
                        ))}
                      <Input
                        aria-label={`Line ${i + 1} note`}
                        className="h-8 px-2 text-[0.8125rem]"
                        placeholder="Note (optional)"
                        maxLength={120}
                        value={l.narration}
                        aria-invalid={!!lineError(i, "narration")}
                        onChange={(e) => setLine(l.key, { narration: e.target.value })}
                      />
                      <CellError text={lineError(i, "accountId") ?? lineError(i, "partyId") ?? lineError(i, "narration")} />
                    </td>
                    {(["debit", "credit"] as const).map((side) => (
                      <td key={side} className="px-2 py-1.5">
                        <Input
                          aria-label={`Line ${i + 1} ${side}`}
                          className={cell}
                          inputMode="decimal"
                          placeholder={side === "debit" ? (l.credit ? "" : "0.00") : l.debit ? "" : "0.00"}
                          value={l[side]}
                          aria-invalid={!!lineError(i, side) || amount(l[side]) === null}
                          onChange={(e) =>
                            setLine(l.key, side === "debit" ? { debit: e.target.value, credit: e.target.value ? "" : l.credit } : { credit: e.target.value, debit: e.target.value ? "" : l.debit })
                          }
                          onBlur={() => {
                            const v = parseFixed(l[side], 2);
                            if (v !== null) setLine(l.key, { [side]: formatFixed(v, 2) });
                          }}
                          onDoubleClick={() => !l.debit && !l.credit && balanceLine(l)}
                        />
                        <CellError text={lineError(i, side)} />
                      </td>
                    ))}
                    <td className="px-1 py-1.5">
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        aria-label={`Remove line ${i + 1}`}
                        disabled={lines.length <= 2}
                        onClick={() => setLines((ls) => ls.filter((x) => x.key !== l.key))}
                      >
                        <Trash2 className="text-muted-foreground" />
                      </Button>
                    </td>
                  </tr>
                );
              })}
              <tr className="border-t">
                <td colSpan={2} className="px-2 py-2">
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    disabled={lines.length >= 100}
                    onClick={() => {
                      const l = blank();
                      setLines((ls) => [...ls, l]);
                    }}
                  >
                    <Plus />
                    Add line
                  </Button>
                  {difference !== ZERO && !badAmount && (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() => {
                        const empty = lines.find((l) => !l.debit && !l.credit);
                        if (empty) balanceLine(empty);
                        else {
                          const l = blank();
                          if (difference > ZERO) l.credit = formatFixed(difference, 2);
                          else l.debit = formatFixed(-difference, 2);
                          setLines((ls) => [...ls, l]);
                        }
                      }}
                    >
                      Balance it
                    </Button>
                  )}
                </td>
                <td className="px-2 py-2 text-right font-semibold tabular-nums">{formatAmount(debits)}</td>
                <td className="px-2 py-2 text-right font-semibold tabular-nums">{formatAmount(credits)}</td>
                <td />
              </tr>
            </tbody>
          </table>
        </div>
      </Card>

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
        <p className="text-[0.8125rem] text-muted-foreground">
          Stock in hand is not offered: it changes only through stock adjustments, transfers, invoices and bills, so the books always match the stock
          ledger. Double-click an empty amount to fill in what balances the entry.
        </p>
        <Card>
          <CardBody className="space-y-2 text-sm">
            <div className="flex justify-between">
              <span>Debits</span>
              <span className="tabular-nums">{rupees(debits)}</span>
            </div>
            <div className="flex justify-between">
              <span>Credits</span>
              <span className="tabular-nums">{rupees(credits)}</span>
            </div>
            <div className="flex items-baseline justify-between border-t pt-3">
              <span className="font-semibold">Difference</span>
              <span className={cn("text-xl font-semibold tabular-nums", difference !== ZERO ? "text-destructive" : "text-success")}>
                {difference === ZERO ? "Balanced" : rupees(difference < ZERO ? -difference : difference)}
              </span>
            </div>
            {difference !== ZERO && (
              <p className="text-[0.75rem] text-muted-foreground">{difference > ZERO ? "Debits are more than credits." : "Credits are more than debits."}</p>
            )}
            {badAmount && <p className="text-[0.75rem] text-destructive">Some amounts are not valid: use up to 2 decimals.</p>}
          </CardBody>
        </Card>
      </div>

      <div className="sticky bottom-4 z-20">
        <Card className="flex flex-wrap items-center justify-end gap-2 px-4 py-3 shadow-lg">
          <span className="mr-auto text-[0.8125rem] text-muted-foreground">
            {entry ? `Draft · saved by ${entry.updatedBy ?? entry.createdBy}` : "Not saved yet"}
            {!canApprove && " · someone who can approve will post it"}
          </span>
          <Link href={href(entry ? `finance/journals/${entry.id}` : "finance/journals")} className={buttonClass("ghost")}>
            Cancel
          </Link>
          <Button type="submit" variant={canApprove ? "outline" : "primary"} disabled={(!companyCommon && branchGuard.blocked) || (!entry && !identity.ready)} loading={save.isPending && save.variables === false}>
            Save draft
          </Button>
          {canApprove && (
            <Button type="button" loading={save.isPending && save.variables === true} disabled={save.isPending || future || (!companyCommon && branchGuard.blocked) || (!entry && !identity.ready)} onClick={() => submit(true)}>
              Save and approve
            </Button>
          )}
        </Card>
      </div>
    </form>
  );
}

/** A select of the open accounts, by group; Stock in hand is listed but cannot be chosen. */
function AccountSelect({
  id,
  label,
  accounts,
  value,
  invalid,
  onChange,
}: {
  id: string;
  label: string;
  accounts: AccountOption[];
  value: string;
  invalid: boolean;
  onChange: (id: string) => void;
}) {
  const groups: { name: string; nature: Nature; items: AccountOption[] }[] = [];
  for (const a of accounts) {
    let g = groups.find((x) => x.name === a.groupName);
    if (!g) groups.push((g = { name: a.groupName, nature: a.nature, items: [] }));
    g.items.push(a);
  }
  groups.sort((x, y) => NATURES.indexOf(x.nature) - NATURES.indexOf(y.nature));
  const known = !value || accounts.some((a) => a.id === value);
  return (
    <Select id={id} aria-label={label} className="[&_select]:h-9 [&_select]:text-[0.8125rem]" value={value} aria-invalid={invalid} onChange={(e) => onChange(e.target.value)}>
      <option value="" disabled>
        Choose an account…
      </option>
      {!known && <option value={value}>An account that is now closed</option>}
      {groups.map((g) => (
        <optgroup key={g.name} label={`${NATURE_LABEL[g.nature]} · ${g.name}`}>
          {g.items.map((a) => (
            <option key={a.id} value={a.id} disabled={!a.postable}>
              {a.code} {a.name}
              {!a.postable ? " (stock documents only)" : ""}
            </option>
          ))}
        </optgroup>
      ))}
    </Select>
  );
}

function CellError({ text }: { text?: string }) {
  return text ? <p className="mt-1 text-[0.75rem] leading-tight text-destructive">{text}</p> : null;
}

export function JournalEditRoute() {
  const { entryId } = useParams<{ entryId: string }>();
  return <JournalFormView key={entryId} entryId={entryId} />;
}
