"use client";

import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { CheckCheck, Download, Landmark, Undo2 } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import {
  amountOrBlank,
  downloadFile,
  formatFixed,
  parseFixed,
  rupees,
  SOURCE_LABEL,
  useFinance,
  useFinanceCall,
  type BankLine,
  type BankResponse,
} from "@/lib/finance";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Checkbox, EmptyState, Select } from "@/components/ui/controls";
import { Alert, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { StatementImportButton } from "./bank-import";
import { fieldErrors, FinancePage, formatDate, Loaded, Segmented } from "./shared";

type Show = "uncleared" | "cleared";
const key = (l: BankLine) => `${l.entryId}:${l.lineNo}`;

export function BankView() {
  const { companyId, href } = useCompany();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const show = (get("show") || "uncleared") as Show;
  const setParams = (next: Record<string, string>) => {
    const p = new URLSearchParams(params);
    for (const [k, v] of Object.entries(next)) {
      if (v) p.set(k, v);
      else p.delete(k);
    }
    router.replace(`${pathname}${p.size ? `?${p}` : ""}`, { scroll: false });
  };
  const query = new URLSearchParams({ account: get("account"), asOf: get("asOf"), show, from: get("from") });
  const res = useFinance<BankResponse>(`bank?${query}`, { keepPrevious: true });

  const exportCsv = useMutation({
    mutationFn: () => downloadFile(`/c/${companyId}/finance/bank/export?account=${res.data?.account?.id}&asOf=${res.data?.asOf}`, null),
    onError: (e) => toast.error(errorMessage(e)),
  });

  return (
    <FinancePage
      resource="finance.bank"
      title="Bank reconciliation"
      description="Mark each line cleared on the day the bank statement shows it. What is left explains the gap between the books and the statement."
      actions={
        res.data?.account && (
          <>
            {res.data.can.import && <StatementImportButton account={res.data.account} />}
            {res.data.can.download && (
              <Button variant="outline" loading={exportCsv.isPending} onClick={() => exportCsv.mutate()}>
                <Download />
                Export statement
              </Button>
            )}
          </>
        )
      }
    >
      <Loaded query={res} rows={8}>
        {(d) =>
          !d.account ? (
            <Card>
              <EmptyState icon={<Landmark />} title="No bank account in the chart">
                Add an account under Cash and bank in the chart of accounts.
              </EmptyState>
            </Card>
          ) : (
            <div className={cn(res.isPlaceholderData && "opacity-60 transition-opacity")}>
              <div className="mb-4 flex flex-wrap items-end gap-3">
                {d.accounts.length > 1 && (
                  <Field label="Account" htmlFor="bank-account">
                    <Select id="bank-account" className="w-60" value={d.account.id} onChange={(e) => setParams({ account: e.target.value })}>
                      {d.accounts.map((a) => (
                        <option key={a.id} value={a.id}>
                          {a.code} {a.name}
                        </option>
                      ))}
                    </Select>
                  </Field>
                )}
                <Field label="Statement date" htmlFor="bank-asof">
                  <Input id="bank-asof" type="date" className="w-44" value={d.asOf} max={d.today} onChange={(e) => setParams({ asOf: e.target.value })} />
                </Field>
                <Segmented<Show>
                  label="Lines"
                  value={show}
                  onChange={(v) => setParams({ show: v === "uncleared" ? "" : v })}
                  options={[
                    { value: "uncleared", label: "Not yet in the bank", count: d.summary.unclearedReceiptsCount + d.summary.unclearedPaymentsCount },
                    { value: "cleared", label: "Cleared" },
                  ]}
                />
                {show === "cleared" && (
                  <Field label="Cleared from" htmlFor="bank-from">
                    <Input id="bank-from" type="date" className="w-44" value={d.from} max={d.asOf} onChange={(e) => setParams({ from: e.target.value })} />
                  </Field>
                )}
              </div>
              <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_22rem]">
                <Lines key={`${d.account.id}|${d.asOf}|${show}`} data={d} show={show} journalHref={(id) => href(`finance/journals/${id}`)} />
                <div className="space-y-6">
                  <Summary key={`${d.account.id}|${d.asOf}`} data={d} />
                  <History data={d} />
                </div>
              </div>
            </div>
          )
        }
      </Loaded>
    </FinancePage>
  );
}

function Lines({ data: d, show, journalHref }: { data: BankResponse; show: Show; journalHref: (id: string) => string }) {
  const { call, refresh } = useFinanceCall();
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [clearedOn, setClearedOn] = useState(d.asOf);
  const mark = useMutation({
    mutationFn: (clear: boolean) =>
      call<{ cleared: number; uncleared: number }>("bank/clearances", "PUT", {
        accountId: d.account!.id,
        lines: d.lines.filter((l) => picked.has(key(l))).map((l) => ({ entryId: l.entryId, lineNo: l.lineNo, clearedOn: clear ? clearedOn : null })),
      }),
    onSuccess: (r) => {
      toast.success(r.cleared ? `${r.cleared} line${r.cleared === 1 ? "" : "s"} marked cleared.` : `${r.uncleared} line${r.uncleared === 1 ? "" : "s"} marked not cleared.`);
      setPicked(new Set());
      refresh();
    },
  });
  const errors = Object.values(fieldErrors(mark.error));
  const all = d.lines.length > 0 && picked.size === d.lines.length;
  const toggle = (k: string) =>
    setPicked((s) => {
      const n = new Set(s);
      if (n.has(k)) n.delete(k);
      else n.add(k);
      return n;
    });
  const pickedTotal = d.lines
    .filter((l) => picked.has(key(l)))
    .reduce((t, l) => t + (parseFixed(l.debit, 2) ?? BigInt(0)) - (parseFixed(l.credit, 2) ?? BigInt(0)), BigInt(0));

  return (
    <Card className="overflow-hidden">
      {d.can.clear && d.lines.length > 0 && (
        <div className="flex flex-wrap items-center gap-2 border-b p-3">
          <span className="text-[0.8125rem] text-muted-foreground">
            {picked.size === 0 ? "Tick the lines the statement shows." : `${picked.size} picked · net ${rupees(formatFixed(pickedTotal, 2))}`}
          </span>
          <span className="ml-auto flex flex-wrap items-center gap-2">
            {show === "uncleared" ? (
              <>
                <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
                  Cleared on
                  <Input type="date" className="h-8 w-40" value={clearedOn} max={d.today} onChange={(e) => setClearedOn(e.target.value)} />
                </label>
                <Button size="sm" disabled={picked.size === 0} loading={mark.isPending} onClick={() => mark.mutate(true)}>
                  <CheckCheck />
                  Mark cleared
                </Button>
              </>
            ) : (
              <Button size="sm" variant="outline" disabled={picked.size === 0} loading={mark.isPending} onClick={() => mark.mutate(false)}>
                <Undo2 />
                Mark not cleared
              </Button>
            )}
          </span>
        </div>
      )}
      {mark.error && (
        <Alert tone="error" className="m-3">
          {errors.length ? errors.join(" ") : errorMessage(mark.error)}
        </Alert>
      )}
      {d.lines.length === 0 ? (
        <EmptyState icon={<CheckCheck />} title={show === "uncleared" ? "Everything up to this date is cleared" : "Nothing cleared in these dates"}>
          {show === "uncleared" ? "Every line in the books up to the statement date has been matched with the bank." : "Choose an earlier date to start from."}
        </EmptyState>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full min-w-[46rem] text-sm">
            <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
              <tr>
                {d.can.clear && (
                  <th className="w-10 px-3 py-2.5">
                    <Checkbox
                      aria-label="Pick every line"
                      checked={all ? true : picked.size > 0 ? "indeterminate" : false}
                      onCheckedChange={(v) => setPicked(v ? new Set(d.lines.map(key)) : new Set())}
                    />
                  </th>
                )}
                <th className="px-2 py-2.5 font-medium">Date</th>
                <th className="px-2 py-2.5 font-medium">Entry</th>
                <th className="px-2 py-2.5 text-right font-medium">Receipt</th>
                <th className="px-2 py-2.5 text-right font-medium">Payment</th>
                <th className="px-3 py-2.5 font-medium">{show === "uncleared" ? "Status" : "Cleared on"}</th>
              </tr>
            </thead>
            <tbody>
              {d.lines.map((l) => {
                const k = key(l);
                const label = l.reversal ? `Reversal of a ${SOURCE_LABEL[l.source].toLowerCase()}` : SOURCE_LABEL[l.source];
                return (
                  <tr key={k} className={cn("border-t align-top", picked.has(k) && "bg-primary/5")}>
                    {d.can.clear && (
                      <td className="px-3 py-3">
                        <Checkbox aria-label={`Pick ${l.number ?? "line"} of ${formatDate(l.date)}`} checked={picked.has(k)} onCheckedChange={() => toggle(k)} />
                      </td>
                    )}
                    <td className="whitespace-nowrap px-2 py-3 tabular-nums">{formatDate(l.date)}</td>
                    <td className="max-w-md px-2 py-3">
                      {d.can.journal ? (
                        <Link href={journalHref(l.entryId)} className="font-medium hover:underline">
                          {l.number ?? "Entry"}
                        </Link>
                      ) : (
                        <span className="font-medium">{l.number}</span>
                      )}
                      <span className="text-[0.75rem] text-muted-foreground"> · {label}</span>
                      <div className="text-[0.8125rem]">
                        {l.party && <span className="font-medium">{l.party}</span>}
                        {l.instrument && <span className="text-muted-foreground"> · {l.instrument}</span>}
                      </div>
                      <div className="line-clamp-1 text-[0.75rem] text-muted-foreground">
                        {l.narration} · {l.branch}
                      </div>
                    </td>
                    <td className="whitespace-nowrap px-2 py-3 text-right tabular-nums text-success">{amountOrBlank(l.debit)}</td>
                    <td className="whitespace-nowrap px-2 py-3 text-right tabular-nums">{amountOrBlank(l.credit)}</td>
                    <td className="whitespace-nowrap px-3 py-3 text-[0.8125rem]">
                      {l.clearedOn ? (
                        <span className="tabular-nums">{show === "uncleared" ? `Cleared ${formatDate(l.clearedOn)}` : formatDate(l.clearedOn)}</span>
                      ) : (
                        <span className="text-muted-foreground">{l.cancelled ? "Cancelled" : "Not in the bank"}</span>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      {d.truncated && <p className="border-t p-3 text-[0.8125rem] text-muted-foreground">Only the first 2,000 lines are shown. Clear the older ones first.</p>}
    </Card>
  );
}

function Summary({ data: d }: { data: BankResponse }) {
  const { call, refresh } = useFinanceCall();
  const last = d.history.find((h) => h.statementDate === d.asOf);
  const [statement, setStatement] = useState(last?.statementBalance ?? "");
  const s = d.summary;
  const typed = parseFixed(statement, 2);
  const expected = parseFixed(s.bankBalance, 2) ?? BigInt(0);
  const diff = typed === null ? null : typed - expected;
  const save = useMutation({
    mutationFn: () => call<{ difference: string }>("bank/reconciliations", "POST", { accountId: d.account!.id, statementDate: d.asOf, statementBalance: statement }),
    onSuccess: (r) => {
      toast.success(/[1-9]/.test(r.difference) ? `Saved, with a difference of ${rupees(r.difference)} still to find.` : "Saved. The books agree with the statement.");
      refresh();
    },
  });
  const errors = fieldErrors(save.error);

  return (
    <Card className="h-fit">
      <CardHeader title={`As of ${formatDate(d.asOf)}`} description={`${d.account!.code} ${d.account!.name}, every branch.`} />
      <CardBody className="space-y-2 text-sm">
        <Row label="Balance as per books" value={s.bookBalance} />
        <Row label={`Less receipts not yet in the bank (${s.unclearedReceiptsCount})`} value={/[1-9]/.test(s.unclearedReceipts) ? `-${s.unclearedReceipts}` : s.unclearedReceipts} muted />
        <Row label={`Add payments not yet in the bank (${s.unclearedPaymentsCount})`} value={s.unclearedPayments} muted />
        <div className="flex items-baseline justify-between border-t pt-2 font-semibold">
          <span>The statement should show</span>
          <span className="tabular-nums">{rupees(s.bankBalance)}</span>
        </div>
        {d.can.save && (
          <form
            className="space-y-2 border-t pt-3"
            onSubmit={(e) => {
              e.preventDefault();
              save.mutate();
            }}
          >
            <Field
              label="Closing balance on the statement (₹)"
              htmlFor="bank-statement"
              error={errors.statementBalance}
              hint="Use a minus sign for an overdraft."
            >
              <Input
                id="bank-statement"
                inputMode="decimal"
                className="text-right tabular-nums"
                value={statement}
                aria-invalid={!!errors.statementBalance || (statement !== "" && typed === null)}
                onChange={(e) => setStatement(e.target.value)}
              />
            </Field>
            {diff !== null && statement.trim() !== "" && (
              <p className={cn("flex justify-between font-semibold", diff === BigInt(0) ? "text-success" : "text-destructive")}>
                <span>Difference</span>
                <span className="tabular-nums">{diff === BigInt(0) ? "None: reconciled" : rupees(formatFixed(diff, 2))}</span>
              </p>
            )}
            {save.error && !errors.statementBalance && <Alert tone="error">{errorMessage(save.error)}</Alert>}
            <Button type="submit" className="w-full" disabled={statement.trim() === ""} loading={save.isPending}>
              Save reconciliation
            </Button>
          </form>
        )}
      </CardBody>
    </Card>
  );
}

function History({ data: d }: { data: BankResponse }) {
  if (d.history.length === 0) return null;
  return (
    <Card className="h-fit">
      <CardHeader title="Saved reconciliations" />
      <ul className="divide-y text-sm">
        {d.history.map((h) => (
          <li key={h.id} className="flex items-baseline justify-between gap-2 px-5 py-2.5">
            <span>
              <span className="font-medium tabular-nums">{formatDate(h.statementDate)}</span>
              <span className="block text-[0.75rem] text-muted-foreground">
                Statement {rupees(h.statementBalance)} · {h.createdBy}
              </span>
            </span>
            <span className={cn("text-[0.8125rem] tabular-nums", /[1-9]/.test(h.difference) ? "text-destructive" : "text-success")}>
              {/[1-9]/.test(h.difference) ? `Off by ${rupees(h.difference)}` : "Reconciled"}
            </span>
          </li>
        ))}
      </ul>
    </Card>
  );
}

function Row({ label, value, muted }: { label: string; value: string; muted?: boolean }) {
  return (
    <div className={cn("flex justify-between gap-3", muted && "text-muted-foreground")}>
      <span>{label}</span>
      <span className="tabular-nums">{rupees(value)}</span>
    </div>
  );
}
