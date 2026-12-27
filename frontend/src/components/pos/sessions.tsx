"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Plus, Wallet } from "lucide-react";
import { toast } from "sonner";
import { formatAmount, usePOS, usePOSCall, type BranchRef, type SessionsResponse, type SessionStatus } from "@/lib/pos";
import { cn, formatDateTime } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { EmptyState, FormDialog, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { BranchFilter, fieldErrors, formatDate, formError, Loaded, Pager, POSPage, Segmented, useDefaultBranch } from "./shared";
import { ListDateFilter } from "@/components/documents/list-dates";
import { resolveListDates } from "@/lib/list-dates";

export function SessionsView() {
  const { href } = useCompany();
  const [status, setStatus] = useState<"" | SessionStatus>("");
  const [branch, setBranch] = useState("");
  const [range, setRange] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState("25");
  const dates = resolveListDates({ range, from, to });
  const list = usePOS<SessionsResponse>(`sessions?${new URLSearchParams({ status, branch, from: dates.from, to: dates.to, page: String(page), pageSize })}`, { keepPrevious: true });
  const [opening, setOpening] = useState(false);
  const counts = list.data?.counts ?? {};

  return (
    <POSPage
      resource="pos.session"
      title="Cash sessions"
      description="A cashier opens a session with the cash in the drawer, bills in it through the day, and closes it by counting the drawer. Any difference is booked to Cash short and excess."
      actions={
        list.data?.can.open && (
          <Button onClick={() => setOpening(true)}>
            <Plus />
            Open a session
          </Button>
        )
      }
    >
      <Card className="overflow-hidden">
        <div className="flex flex-wrap items-center gap-2 border-b p-4">
          <BranchFilter
            branches={list.data?.branches}
            value={branch}
            onChange={(v) => {
              setBranch(v);
              setPage(1);
            }}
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
          <Segmented
            label="Status"
            value={status}
            onChange={(v) => {
              setStatus(v);
              setPage(1);
            }}
            options={[
              { value: "", label: `All ${(counts.open ?? 0) + (counts.closed ?? 0)}` },
              { value: "open", label: `Open ${counts.open ?? 0}` },
              { value: "closed", label: `Closed ${counts.closed ?? 0}` },
            ]}
          />
        </div>
        <Loaded query={list} rows={6}>
          {(data) =>
            data.sessions.length === 0 ? (
              <EmptyState icon={<Wallet />} title="No cash sessions here yet">
                {data.can.open && "Open one with the cash in the drawer before the first bill of the day."}
              </EmptyState>
            ) : (
              <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                <Table>
                  <THead>
                    <tr>
                      <TH>Session</TH>
                      <TH>Cashier</TH>
                      <TH>Store</TH>
                      <TH className="text-right">Bills</TH>
                      <TH className="text-right">Sales</TH>
                      <TH className="text-right">Cash expected</TH>
                      <TH className="text-right">Difference</TH>
                      <TH>Status</TH>
                    </tr>
                  </THead>
                  <tbody>
                    {data.sessions.map((s) => (
                      <TR key={s.id}>
                        <TD>
                          <Link href={href(`pos/sessions/${s.id}`)} className="font-medium text-primary hover:underline">
                            {s.number}
                          </Link>
                          <div className="text-[0.75rem] text-muted-foreground">{formatDate(s.date)}</div>
                        </TD>
                        <TD>
                          {s.openedBy}
                          <div className="text-[0.75rem] text-muted-foreground">Opened {formatDateTime(s.openedAt)}</div>
                        </TD>
                        <TD>{s.branch}</TD>
                        <TD className="text-right tabular-nums">{s.sales}</TD>
                        <TD className="text-right tabular-nums">{formatAmount(s.total)}</TD>
                        <TD className="text-right tabular-nums">{formatAmount(s.expectedCash)}</TD>
                        <TD className={cn("text-right tabular-nums", s.difference && Number(s.difference) < 0 && "text-destructive")}>
                          {s.difference === null ? "—" : formatAmount(s.difference)}
                        </TD>
                        <TD>
                          <Badge tone={s.status === "open" ? "warning" : "success"}>{s.status === "open" ? "Open" : "Closed"}</Badge>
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
      {opening && list.data && <OpenSessionDialog branches={list.data.openBranches} onClose={() => setOpening(false)} />}
    </POSPage>
  );
}

/** Opens a cash session at a store and goes to the billing screen. */
export function OpenSessionDialog({ branches, onClose, stay }: { branches: BranchRef[]; onClose: () => void; stay?: boolean }) {
  const router = useRouter();
  const { href } = useCompany();
  const { call, refresh } = usePOSCall();
  const defaultBranch = useDefaultBranch(branches);
  const [branchId, setBranchId] = useState(defaultBranch);
  const [cash, setCash] = useState("");
  const open = useMutation({
    mutationFn: () => call<{ id: string; number: string }>("sessions", "POST", { branchId, openingCash: cash || "0" }),
    onSuccess: ({ number }) => {
      toast.success(`Session ${number} opened.`);
      refresh();
      onClose();
      if (!stay) router.push(href("pos/sales/new"));
    },
  });
  const errors = fieldErrors(open.error);
  const general = formError(open.error, ["branchId", "openingCash"]);

  return (
    <FormDialog
      open
      onOpenChange={(v) => !v && onClose()}
      className="max-w-md"
      title="Open a cash session"
      description="Count the cash in the drawer first. You bill in your own session until you close it."
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="pos-open" type="submit" loading={open.isPending} disabled={branches.length === 0 || !branchId}>
            Open session
          </Button>
        </>
      }
    >
      {branches.length === 0 ? (
        <Alert tone="info">You may not open cash sessions at any store.</Alert>
      ) : (
        <form
          id="pos-open"
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            open.mutate();
          }}
        >
          {general && <Alert tone="error">{general}</Alert>}
          <Field label="Store" htmlFor="pos-open-branch" error={errors.branchId}>
            <Select id="pos-open-branch" value={branchId} onChange={(e) => setBranchId(e.target.value)}>
              {!branchId && <option value="">Choose a branch</option>}
              {branches.map((b) => (
                <option key={b.id} value={b.id}>
                  {b.name}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="Cash in the drawer" htmlFor="pos-open-cash" error={errors.openingCash} hint="The float you start with, in rupees.">
            <Input id="pos-open-cash" inputMode="decimal" autoFocus className="text-right tabular-nums" placeholder="0" value={cash} onChange={(e) => setCash(e.target.value)} />
          </Field>
        </form>
      )}
    </FormDialog>
  );
}

export function SessionsLink({ className }: { className?: string }) {
  const { href } = useCompany();
  return (
    <Link href={href("pos/sessions")} className={buttonClass("outline", "sm", className)}>
      <Wallet />
      Cash sessions
    </Link>
  );
}
