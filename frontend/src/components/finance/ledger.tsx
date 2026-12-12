"use client";

import Link from "next/link";
import { useParams, usePathname, useRouter, useSearchParams } from "next/navigation";
import { useMutation } from "@tanstack/react-query";
import { BookOpen, Download, Lock, X } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { amountOrBlank, downloadFile, SOURCE_LABEL, useFinance, type AccountLedgerResponse, type Party } from "@/lib/finance";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState, Select } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";
import { Balance, FinancePage, formatDate, Loaded, Lookup } from "./shared";

export function AccountLedgerRoute() {
  const { accountId } = useParams<{ accountId: string }>();
  return <AccountLedgerView key={accountId} accountId={accountId} />;
}

/** Every posting to one account over a period, with the opening and running balance. */
function AccountLedgerView({ accountId }: { accountId: string }) {
  const { companyId, branchId, href } = useCompany();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const setParams = (next: Record<string, string>) => {
    const p = new URLSearchParams(params);
    for (const [k, v] of Object.entries(next)) {
      if (v) p.set(k, v);
      else p.delete(k);
    }
    router.replace(`${pathname}${p.size ? `?${p}` : ""}`, { scroll: false });
  };
  const query = new URLSearchParams();
  for (const k of ["from", "to", "party"]) if (get(k)) query.set(k, get(k));
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const res = useFinance<AccountLedgerResponse>(`accounts/${accountId}/ledger?${query}`, { keepPrevious: true });

  const exportCsv = useMutation({
    mutationFn: () => downloadFile(`/c/${companyId}/finance/accounts/${accountId}/ledger/export?${query}`, branchId),
    onError: (e) => toast.error(errorMessage(e)),
  });

  const l = res.data?.ledger;
  const a = l?.account;
  const title = a ? `${a.code} ${a.name}` : "Account ledger";

  return (
    <FinancePage resource="finance.account" title={title} bare>
      <PageHeader
        title={title}
        description={
          a && (
            <span className="flex flex-wrap items-center gap-2">
              <Badge tone="neutral">{a.groupName}</Badge>
              {a.systemKey && (
                <span className="inline-flex items-center gap-1 text-[0.8125rem]">
                  <Lock className="size-3.5" />
                  Used by postings
                </span>
              )}
              {!a.active && <Badge tone="outline">Closed</Badge>}
              {a.description && <span className="text-[0.8125rem]">{a.description}</span>}
            </span>
          )
        }
        crumbs={[{ label: "Finance" }, { label: "Chart of accounts", href: href("finance/accounts") }, { label: a?.code ?? "Ledger" }]}
        actions={
          res.data?.can.download && (
            <Button variant="outline" loading={exportCsv.isPending} onClick={() => exportCsv.mutate()}>
              <Download />
              Export
            </Button>
          )
        }
      />
      <Card className="mb-6 flex flex-wrap items-center gap-2 p-4">
        <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
          From
          <Input type="date" className="h-9 w-[9.5rem]" value={get("from") || l?.from || ""} max={get("to") || l?.to} onChange={(e) => setParams({ from: e.target.value })} />
        </label>
        <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
          to
          <Input type="date" className="h-9 w-[9.5rem]" value={get("to") || l?.to || ""} min={get("from") || l?.from} onChange={(e) => setParams({ to: e.target.value })} />
        </label>
        {!branchId && (res.data?.branches.length ?? 0) > 1 && (
          <Select aria-label="Branch" className="w-44 [&_select]:h-9" value={get("branch")} onChange={(e) => setParams({ branch: e.target.value })}>
            <option value="">All branches</option>
            {res.data?.branches.map((b) => (
              <option key={b.id} value={b.id}>
                {b.name}
              </option>
            ))}
          </Select>
        )}
        {a?.partyType &&
          (l?.party ? (
            <span className="inline-flex h-9 items-center gap-1 rounded-md border bg-muted/40 pl-3 pr-1 text-[0.8125rem]">
              {l.party.name}
              <Button variant="ghost" size="icon-sm" aria-label={`Show every ${a.partyType}`} onClick={() => setParams({ party: "" })}>
                <X />
              </Button>
            </span>
          ) : (
            <div className="w-64">
              <Lookup<Party>
                module="finance"
                id="ledger-party"
                ariaLabel={`Only one ${a.partyType}`}
                className="h-9 text-[0.8125rem]"
                placeholder={`Only one ${a.partyType}…`}
                path={(q) => `parties?type=${a.partyType}&q=${encodeURIComponent(q)}`}
                onPick={(p) => setParams({ party: p.id })}
                render={(p) => (
                  <div>
                    <div className="font-medium">{p.name}</div>
                    <div className="text-[0.75rem] text-muted-foreground">
                      {p.code}
                      {p.gstin && ` · ${p.gstin}`}
                    </div>
                  </div>
                )}
              />
            </div>
          ))}
        {(get("from") || get("to") || get("branch") || get("party")) && (
          <Button variant="ghost" size="sm" onClick={() => setParams({ from: "", to: "", branch: "", party: "" })}>
            <X />
            Clear
          </Button>
        )}
      </Card>

      <Loaded query={res} rows={8}>
        {(data) => {
          const d = data.ledger;
          const nature = d.account.nature;
          return (
            <>
              <div className="mb-6 grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
                <Stat label={`Opening, ${formatDate(d.from)}`}>
                  <Balance value={d.opening} nature={nature} />
                </Stat>
                <Stat label="Debits in the period">{amountOrBlank(d.debit) || "0.00"}</Stat>
                <Stat label="Credits in the period">{amountOrBlank(d.credit) || "0.00"}</Stat>
                <Stat label={`Closing, ${formatDate(d.to)}`} strong>
                  <Balance value={d.closing} nature={nature} />
                </Stat>
              </div>
              {d.truncated && (
                <Alert className="mb-4" title="Only the first 2,000 postings are shown">
                  Choose a shorter period to see the rest. The closing balance above counts only the postings shown; the export has the same limit.
                </Alert>
              )}
              <Card className={cn("overflow-hidden", res.isPlaceholderData && "opacity-60 transition-opacity")}>
                {d.rows.length === 0 ? (
                  <EmptyState icon={<BookOpen />} title="Nothing posted to this account in the period">
                    {d.opening !== "0.00" && "Its balance is carried from before."}
                  </EmptyState>
                ) : (
                  <div className="overflow-x-auto">
                    <table className="w-full min-w-[56rem] text-sm">
                      <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
                        <tr>
                          <th className="px-4 py-2.5 font-medium">Date</th>
                          <th className="px-2 py-2.5 font-medium">Entry</th>
                          <th className="px-2 py-2.5 font-medium">Narration</th>
                          <th className="px-2 py-2.5 text-right font-medium">Debit</th>
                          <th className="px-2 py-2.5 text-right font-medium">Credit</th>
                          <th className="px-4 py-2.5 text-right font-medium">Balance</th>
                        </tr>
                      </thead>
                      <tbody>
                        <tr className="border-t bg-muted/20 text-muted-foreground">
                          <td className="px-4 py-2 tabular-nums">{formatDate(d.from)}</td>
                          <td className="px-2 py-2" colSpan={4}>
                            Opening balance
                          </td>
                          <td className="px-4 py-2 text-right">
                            <Balance value={d.opening} nature={nature} />
                          </td>
                        </tr>
                        {d.rows.map((r, i) => (
                          <tr key={`${r.entryId}-${i}`} className={cn("border-t align-top", r.reversal && "text-muted-foreground")}>
                            <td className="whitespace-nowrap px-4 py-2.5 tabular-nums">{formatDate(r.date)}</td>
                            <td className="whitespace-nowrap px-2 py-2.5">
                              {data.can.journal ? (
                                <Link href={href(`finance/journals/${r.entryId}`)} className="font-medium hover:underline">
                                  {r.number ?? "—"}
                                </Link>
                              ) : (
                                <span className="font-medium">{r.number ?? "—"}</span>
                              )}
                              <div className="text-[0.75rem] text-muted-foreground">
                                {r.reversal ? "Reversal" : SOURCE_LABEL[r.source]}
                                {!branchId && !get("branch") && ` · ${r.branch.code}`}
                              </div>
                            </td>
                            <td className="px-2 py-2.5">
                              <span className={cn(r.status === "cancelled" && "line-through decoration-muted-foreground/60")}>{r.narration}</span>
                              {(() => {
                                const extra = [r.party && !r.narration.includes(r.party.name) ? r.party.name : "", r.note].filter(Boolean).join(" · ");
                                return extra && <div className="text-[0.75rem] text-muted-foreground">{extra}</div>;
                              })()}
                            </td>
                            <td className="px-2 py-2.5 text-right tabular-nums">{amountOrBlank(r.debit)}</td>
                            <td className="px-2 py-2.5 text-right tabular-nums">{amountOrBlank(r.credit)}</td>
                            <td className="px-4 py-2.5 text-right">
                              <Balance value={r.balance} nature={nature} />
                            </td>
                          </tr>
                        ))}
                      </tbody>
                      <tfoot>
                        <tr className="border-t bg-muted/30 font-semibold">
                          <td className="px-4 py-3" colSpan={3}>
                            Closing balance
                          </td>
                          <td className="px-2 py-3 text-right tabular-nums">{amountOrBlank(d.debit)}</td>
                          <td className="px-2 py-3 text-right tabular-nums">{amountOrBlank(d.credit)}</td>
                          <td className="px-4 py-3 text-right">
                            <Balance value={d.closing} nature={nature} />
                          </td>
                        </tr>
                      </tfoot>
                    </table>
                  </div>
                )}
              </Card>
              <p className="mt-3 text-[0.8125rem] text-muted-foreground">
                A cancelled document stays in the ledger, struck through, with its reversal beside it on the same date, so the two cancel out.
              </p>
            </>
          );
        }}
      </Loaded>
    </FinancePage>
  );
}

function Stat({ label, children, strong }: { label: string; children: React.ReactNode; strong?: boolean }) {
  return (
    <Card className="p-4">
      <p className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">{label}</p>
      <p className={cn("mt-1 tabular-nums", strong ? "text-xl font-semibold" : "text-lg font-medium")}>{children}</p>
    </Card>
  );
}
