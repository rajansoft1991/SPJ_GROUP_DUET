"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Download, ListChecks, Lock, Pencil, Plus, Search, X } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import {
  amountOrBlank,
  downloadFile,
  NATURE_LABEL,
  useFinance,
  useFinanceCall,
  type Account,
  type AccountGroup,
  type AccountsResponse,
  type Nature,
} from "@/lib/finance";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState, FormDialog, Select, Switch, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { CODE_LOCKED } from "@/lib/codes";
import { useCompany } from "@/components/shell/context";
import { Balance, fieldErrors, FinancePage, formatDate, formError, Loaded, Segmented, useDebounced } from "./shared";
import { ChangedCell, ChangedHead } from "@/components/documents/list-columns";
import { ListDateFilter } from "@/components/documents/list-dates";
import { resolveListDates } from "@/lib/list-dates";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";

type StatusFilter = "active" | "inactive" | "all";

const NATURES: Nature[] = ["asset", "liability", "equity", "income", "expense"];

export function AccountsView() {
  const { companyId, branchId, href } = useCompany();
  const router = useRouter();
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState<StatusFilter>("active");
  const [asOf, setAsOf] = useState("");
  const [branch, setBranch] = useState("");
  const [range, setRange] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const q = useDebounced(search.trim());
  const dates = resolveListDates({ range, from, to });
  const params = new URLSearchParams({ q, status: status === "all" ? "" : status, from: dates.from, to: dates.to });
  if (asOf) params.set("asOf", asOf);
  if (!branchId && branch) params.set("branch", branch);
  const list = useFinance<AccountsResponse>(`accounts?${params}`, { keepPrevious: true });
  const [editing, setEditing] = useState<Account | "new" | null>(null);

  const exportCsv = useMutation({
    mutationFn: () => {
      const p = new URLSearchParams(params);
      p.delete("q");
      p.delete("status");
      return downloadFile(`/c/${companyId}/finance/accounts/export?${p}`, branchId);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const filtered = !!(q || asOf || branch);

  return (
    <FinancePage
      resource="finance.account"
      title="Chart of accounts"
      description="The ledger accounts the books are kept in, by group, with each one's balance. Postings from invoices, bills and stock documents use the accounts marked with a lock."
      actions={
        <>
          {list.data?.can.download && (
            <Button variant="outline" loading={exportCsv.isPending} onClick={() => exportCsv.mutate()}>
              <Download />
              Export
            </Button>
          )}
          {list.data?.can.create && (
            <Button onClick={() => setEditing("new")}>
              <Plus />
              Add account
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
              aria-label="Search accounts"
              placeholder="Search by name or code…"
              className="h-9 pl-9"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Segmented
              label="Status"
              value={status}
              onChange={setStatus}
              options={[
                { value: "active", label: "Open" },
                { value: "inactive", label: "Closed" },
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
              }}
            />
            <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
              Balances as of
              <Input type="date" className="h-9 w-[9.5rem]" value={asOf || list.data?.today || ""} onChange={(e) => setAsOf(e.target.value)} />
            </label>
            {!branchId && (list.data?.branches.length ?? 0) > 1 && (
              <Select aria-label="Branch" className="w-44 [&_select]:h-9" value={branch} onChange={(e) => setBranch(e.target.value)}>
                <option value="">All branches</option>
                {list.data?.branches.map((b) => (
                  <option key={b.id} value={b.id}>
                    {b.name}
                  </option>
                ))}
              </Select>
            )}
            {filtered && (
              <Button
                variant="ghost"
                size="sm"
                onClick={() => {
                  setSearch("");
                  setAsOf("");
                  setBranch("");
                }}
              >
                <X />
                Clear
              </Button>
            )}
          </div>
        </div>
        <Loaded query={list} rows={10}>
          {(data) =>
            data.accounts.length === 0 ? (
              <EmptyState icon={<ListChecks />} title="No account matches">
                Try another search, or show closed accounts too.
              </EmptyState>
            ) : (
              <div className={cn("overflow-x-auto", list.isPlaceholderData && "opacity-60 transition-opacity")}>
                <table className="w-full min-w-[44rem] text-sm">
                  <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
                    <tr>
                      <th className="w-24 px-4 py-2.5 font-medium">Code</th>
                      <th className="px-2 py-2.5 font-medium">Account</th>
                      <th className="px-2 py-2.5 text-right font-medium">Debits</th>
                      <th className="px-2 py-2.5 text-right font-medium">Credits</th>
                      <th className="px-2 py-2.5 text-right font-medium">Balance</th>
                      <ChangedHead />
                      <th className="w-12 px-2 py-2.5">
                        <span className="sr-only">Edit</span>
                      </th>
                    </tr>
                  </thead>
                  {NATURES.map((n) => {
                    const groups = data.groups.filter((g) => g.nature === n && data.accounts.some((a) => a.group === g.code));
                    if (groups.length === 0) return null;
                    return (
                      <tbody key={n}>
                        <tr className="border-t bg-muted/30">
                          <th colSpan={7} className="px-4 py-2 text-left text-[0.75rem] font-semibold uppercase tracking-wide">
                            {NATURE_LABEL[n]}
                          </th>
                        </tr>
                        {groups.map((g) => (
                          <GroupRows
                            key={g.code}
                            group={g}
                            accounts={data.accounts.filter((a) => a.group === g.code)}
                            canEdit={data.can.edit}
                            onOpen={data.can.ledger ? (a) => router.push(href(`finance/accounts/${a.id}`)) : undefined}
                            ledgerHref={data.can.ledger ? (a) => href(`finance/accounts/${a.id}`) : undefined}
                            onEdit={setEditing}
                          />
                        ))}
                      </tbody>
                    );
                  })}
                </table>
              </div>
            )
          }
        </Loaded>
      </Card>
      <p className="mt-3 text-[0.8125rem] text-muted-foreground">
        Balances count approved entries up to {formatDate(asOf || list.data?.today)}
        {branch || branchId ? " at the chosen branch" : " at every branch you can see"}. A balance underlined in amber sits on the unusual side for its
        kind of account, such as a bank account in credit.
      </p>
      {editing && list.data && <AccountDialog account={editing === "new" ? null : editing} groups={list.data.groups} branches={list.data.branches} onClose={() => setEditing(null)} />}
    </FinancePage>
  );
}

function GroupRows({
  group,
  accounts,
  canEdit,
  onOpen,
  ledgerHref,
  onEdit,
}: {
  group: AccountGroup;
  accounts: Account[];
  canEdit: boolean;
  onOpen?: (a: Account) => void;
  ledgerHref?: (a: Account) => string;
  onEdit: (a: Account) => void;
}) {
  return (
    <>
      <tr className="border-t">
        <td colSpan={7} className="px-4 pb-1 pt-3 text-[0.8125rem] font-medium text-muted-foreground">
          {group.name}
        </td>
      </tr>
      {accounts.map((a) => (
        <tr
          key={a.id}
          className={cn("border-t border-dashed", onOpen && "cursor-pointer hover:bg-hover/60", !a.active && "text-muted-foreground")}
          onClick={(e) => {
            if (onOpen && !(e.target as HTMLElement).closest("a,button")) onOpen(a);
          }}
        >
          <td className="px-4 py-2.5 font-mono text-[0.8125rem]">{a.code}</td>
          <td className="px-2 py-2.5">
            <span className="inline-flex flex-wrap items-center gap-2">
              {ledgerHref ? (
                <Link href={ledgerHref(a)} className="font-medium hover:underline">
                  {a.name}
                </Link>
              ) : (
                <span className="font-medium">{a.name}</span>
              )}
              {a.systemKey && (
                <span title="Used by postings: its group is fixed and it cannot be closed." className="text-muted-foreground">
                  <Lock className="size-3.5" />
                  <span className="sr-only">Used by postings</span>
                </span>
              )}
              {a.partyType && <Badge tone="neutral">By {a.partyType}</Badge>}
              {!a.active && <Badge tone="outline">Closed</Badge>}
            </span>
            {a.description && <div className="text-[0.75rem] text-muted-foreground">{a.description}</div>}
          </td>
          <td className="px-2 py-2.5 text-right tabular-nums text-muted-foreground">{a.moved ? amountOrBlank(a.debit) : ""}</td>
          <td className="px-2 py-2.5 text-right tabular-nums text-muted-foreground">{a.moved ? amountOrBlank(a.credit) : ""}</td>
          <td className="px-2 py-2.5 text-right font-medium">{a.moved ? <Balance value={a.balance} nature={a.nature} /> : <span className="text-muted-foreground">—</span>}</td>
          <ChangedCell by={a.updatedBy} at={a.updatedAt} createdBy={a.createdBy} createdAt={a.createdAt} />
          <td className="px-2 py-1.5 text-right">
            {canEdit && (
              <Button variant="ghost" size="icon-sm" aria-label={`Edit ${a.name}`} onClick={() => onEdit(a)}>
                <Pencil className="text-muted-foreground" />
              </Button>
            )}
          </td>
        </tr>
      ))}
    </>
  );
}

export function AccountDialog({ account, groups, branches = [], onClose }: { account: Account | null; groups: AccountGroup[]; branches?: { id: string; code: string; name: string }[]; onClose: () => void }) {
  const { call, refresh } = useFinanceCall();
  const identity = useRequestIdentity();
  const [code, setCode] = useState(account?.code ?? "");
  const [name, setName] = useState(account?.name ?? "");
  const [group, setGroup] = useState(account?.group ?? "indirect_expenses");
  const [description, setDescription] = useState(account?.description ?? "");
  const [active, setActive] = useState(account?.active ?? true);
  const [bankDraft, setBankDraft] = useState<{ ownerBranchId: string; operators: string[] } | null>(null);
  const system = !!account?.systemKey;
  const cashBank = group === "cash_bank";

  const bank = useFinance<{ ownerBranchId: string | null; operators: string[]; users: { id: string; name: string }[] }>(
    `accounts/${account?.id}/bank`,
    { enabled: !!account && account.group === "cash_bank" },
  );
  const bankUsers = bank.data?.users ?? [];
  const ownerBranchId = bankDraft?.ownerBranchId ?? bank.data?.ownerBranchId ?? account?.ownerBranchId ?? "";
  const operators = bankDraft?.operators ?? bank.data?.operators ?? [];

  const save = useMutation({
    mutationFn: async () => {
      const body = { code, name, group, description, active };
      if (account) {
        await call<void>(`accounts/${account.id}`, "PUT", body);
        if (cashBank) await call<void>(`accounts/${account.id}/bank`, "PUT", { ownerBranchId: ownerBranchId || null, operators });
        return;
      }
      assertRequestIdentity(true, identity.key);
      await call<{ id: string }>("accounts", "POST", body, { "Idempotency-Key": identity.key });
    },
    onSuccess: () => {
      toast.success(account ? `${name} saved.` : `${code} ${name} added.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["code", "name", "group", "description", "active"]);

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={account ? `Edit ${account.name}` : "Add an account"}
      className="max-w-lg"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="account-form" type="submit" loading={save.isPending}>
            {account ? "Save" : "Add account"}
          </Button>
        </>
      }
    >
      <form
        id="account-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <div className="grid gap-4 sm:grid-cols-[8rem_minmax(0,1fr)]">
          <Field label="Code" htmlFor="ac-code" error={errors.code} hint={account ? CODE_LOCKED : undefined}>
            <Input
              id="ac-code"
              required
              className="font-mono uppercase"
              maxLength={10}
              placeholder="5240"
              autoFocus={!account}
              readOnly={!!account}
              aria-readonly={!!account}
              value={code}
              aria-invalid={!!errors.code}
              onChange={(e) => !account && setCode(e.target.value.toUpperCase())}
            />
          </Field>
          <Field label="Name" htmlFor="ac-name" error={errors.name}>
            <Input id="ac-name" required maxLength={80} autoFocus={!!account} value={name} aria-invalid={!!errors.name} onChange={(e) => setName(e.target.value)} />
          </Field>
        </div>
        <Field
          label="Group"
          htmlFor="ac-group"
          error={errors.group}
          hint={system ? "Fixed: postings use this account." : "Decides where it shows in the balance sheet or profit and loss."}
        >
          <Select id="ac-group" value={group} disabled={system} aria-invalid={!!errors.group} onChange={(e) => setGroup(e.target.value)}>
            {NATURES.map((n) => (
              <optgroup key={n} label={NATURE_LABEL[n]}>
                {groups
                  .filter((g) => g.nature === n)
                  .map((g) => (
                    <option key={g.code} value={g.code}>
                      {g.name}
                    </option>
                  ))}
              </optgroup>
            ))}
          </Select>
        </Field>
        <Field label="Description" htmlFor="ac-desc" error={errors.description} hint="Optional: what goes in this account.">
          <Textarea id="ac-desc" rows={2} maxLength={200} value={description} onChange={(e) => setDescription(e.target.value)} />
        </Field>
        {account && cashBank && (
          <>
            <Field label="Owner" htmlFor="ac-owner" hint="Company common, or one branch. A branch account cannot pay for another branch.">
              <Select id="ac-owner" value={ownerBranchId} onChange={(e) => setBankDraft({ ownerBranchId: e.target.value, operators })}>
                <option value="">Company common</option>
                {branches.map((b) => (
                  <option key={b.id} value={b.id}>
                    {b.name}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="Operators" htmlFor="ac-operators" hint="Leave empty to keep the current payment right. Once anyone is chosen, only those users operate this account.">
              <div id="ac-operators" className="max-h-40 space-y-1 overflow-auto rounded-lg border p-2 text-sm">
                {bankUsers.map((u) => (
                  <label key={u.id} className="flex items-center gap-2">
                    <input
                      type="checkbox"
                      checked={operators.includes(u.id)}
                      onChange={(e) =>
                        setBankDraft({
                          ownerBranchId,
                          operators: e.target.checked ? [...operators, u.id] : operators.filter((id) => id !== u.id),
                        })
                      }
                    />
                    {u.name}
                  </label>
                ))}
                {bankUsers.length === 0 && <p className="text-muted-foreground">No users to list yet.</p>}
              </div>
            </Field>
          </>
        )}
        {account && (
          <div className="flex items-start justify-between gap-4 rounded-lg border p-3">
            <div>
              <label htmlFor="ac-active" className="text-sm font-medium">
                Open for postings
              </label>
              <p className="text-[0.8125rem] text-muted-foreground">
                {system
                  ? "Invoices, bills or stock documents post to this account, so it stays open."
                  : "A closed account keeps its history and balance, but new journal entries cannot use it."}
              </p>
              {errors.active && <p className="mt-1 text-[0.8125rem] text-destructive">{errors.active}</p>}
            </div>
            <Switch id="ac-active" checked={active} disabled={system} onCheckedChange={setActive} />
          </div>
        )}
      </form>
    </FormDialog>
  );
}
