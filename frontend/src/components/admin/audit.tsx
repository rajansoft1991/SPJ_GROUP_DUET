"use client";

import { useDeferredValue, useState } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import { Banknote, ChevronDown, Database, Factory, Globe, IdCard, KeyRound, Landmark, Package, Receipt, ReceiptText, ScrollText, Search, Settings, ShieldCheck, Store, UserCog } from "lucide-react";
import { api } from "@/lib/api";
import { COSTING_LABEL, type AuditEntry, type AuditResponse, type CostingMethod } from "@/lib/admin";
import { formatAmount } from "@/lib/documents";
import { unitChanges } from "@/lib/masters";
import { cn, formatIST, timeAgo } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/controls";
import { Badge, Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { AdminPage, Loaded, Segmented } from "./shared";

type Kind = "" | "auth" | "access" | "role" | "settings" | "sales" | "purchase" | "inventory" | "finance" | "hr" | "payroll" | "manufacturing" | "pos" | "master";

const KIND_ICON = { auth: KeyRound, access: UserCog, role: ShieldCheck, settings: Settings, sales: Receipt, purchase: ReceiptText, inventory: Package, finance: Landmark, hr: IdCard, payroll: Banknote, manufacturing: Factory, pos: Store, master: Database } as const;

const str = (v: unknown) => (typeof v === "string" || typeof v === "number" ? String(v) : "");

const LEVEL_WORD: Record<string, string> = {
  group: "the whole group",
  category: "category",
  subCategory: "sub-category",
  type: "business type",
  company: "company",
  branch: "branch",
};

/** One line in plain words for each kind of entry. */
function describe(e: AuditEntry): string {
  const d = e.details ?? {};
  const who = str(d.user) || str(d.email);
  const where = d.level === "group" ? str(d.at) : `${LEVEL_WORD[str(d.level)] ?? ""} ${str(d.at)}`.trim();
  switch (e.action) {
    case "auth.access_link_requested":
      return d.kind === "invite" ? "Created an invitation link" : "Created a password reset link";
    case "sales.invoice_email_requested":
      return "Reserved an invoice email attempt";
    case "sales.invoice_emailed":
      return e.result === "success" ? "Mail server accepted the invoice" : "Invoice email audit failed";
    case "sales.invoice_email_failed":
      return d.attempted ? "Mail server did not accept the invoice" : "Invoice email stopped before sending";
    case "sales.invoice_email_unconfirmed":
      return "Mail server acceptance unknown. Verify before resending.";
    case "sales.invoice_email_history_failed":
      return "Mail server accepted the invoice. Verify the history before resending.";
    case "sales.invoice_email_exposed":
      return "Counted an invoice export for a dispatch requiring verification";
    case "auth.login":
      return d.mfa === "recovery" ? "Signed in with a recovery code" : d.mfa === "totp" ? "Signed in with two-step sign-in" : "Signed in";
    case "auth.mfa_challenge":
      return "Entered the right password; asked for the two-step code";
    case "auth.mfa_failed":
      return "Entered a wrong two-step sign-in code";
    case "auth.mfa_password_failed":
      return "Entered a wrong password while changing two-step sign-in";
    case "auth.mfa_enabled":
      return "Turned on two-step sign-in";
    case "auth.mfa_disabled":
      return "Turned off two-step sign-in";
    case "auth.mfa_recovery_codes_replaced":
      return "Made new two-step recovery codes";
    case "access.mfa_required":
      return `Made two-step sign-in required for ${who}`;
    case "access.mfa_optional":
      return `Made two-step sign-in optional for ${who}`;
    case "access.mfa_reset":
      return `Reset two-step sign-in for ${who}`;
    case "auth.login_failed":
      return d.reason === "unknown_or_disabled" ? `Sign-in refused for ${str(d.email)}` : "Wrong password entered";
    case "auth.logout":
      return "Signed out";
    case "auth.password_changed":
      return "Changed their password";
    case "auth.password_change_failed":
      return "Tried to change their password with the wrong current password";
    case "auth.password_reset":
      return "Set a new password with an emailed link";
    case "auth.password_reset_requested":
      return "Asked for a password reset link";
    case "auth.password_reset_throttled":
      return "Asked for too many reset links";
    case "auth.refresh_token_reuse":
      return "A sign-in token was reused, so every device was signed out";
    case "auth.session_revoked":
      return "Signed out another device";
    case "access.user_invited":
      return `Invited ${who} as ${str(d.role)} at ${where}`;
    case "access.grant_created":
      return `Gave ${who} ${str(d.role)} at ${where}`;
    case "access.grant_revoked":
      return `Removed ${str(d.role)} at ${where} from ${who}`;
    case "access.overrides_saved":
      return `Saved ${str(d.count)} exception${d.count === 1 ? "" : "s"} for ${who}`;
    case "access.link_queued":
      return d.kind === "invite" ? `Queued an invitation for ${who}` : `Queued a password reset link for ${who}`;
    case "access.link_sent":
      return d.kind === "invite" ? `Sent ${who} a new invitation` : `Sent ${who} a password reset link`;
    case "access.user_enabled":
      return `Let ${who} sign in again`;
    case "access.user_disabled":
      return `Turned off sign-in for ${who}`;
    case "role.created":
      return `Created the role ${str(d.role)}${d.copiedFrom ? `, starting from ${str(d.copiedFrom)}` : ""}`;
    case "role.updated":
      return d.previousName && d.previousName !== d.role ? `Renamed the role ${str(d.previousName)} to ${str(d.role)}` : `Updated the role ${str(d.role)}`;
    case "role.permissions_saved":
      return `Changed permissions of ${str(d.role)}: ${str(d.added)} added, ${str(d.removed)} removed`;
    case "role.approval_limits_saved": {
      const set = Object.entries((d.limits as Record<string, string>) ?? {})
        .map(([what, amt]) => `${what} up to ₹${formatAmount(amt)}`)
        .join(", ");
      return set ? `Set approval limits of ${str(d.role)}: ${set}` : `Removed every approval limit of ${str(d.role)}`;
    }
    case "role.own_records_saved": {
      const screens = (d.screens as string[] | undefined) ?? [];
      return screens.length
        ? `Limited ${str(d.role)} to own records on ${screens.join(", ")}`
        : `Let ${str(d.role)} see everyone's documents again`;
    }
    case "role.deleted":
      return `Deleted the role ${str(d.role)}`;
    case "settings.branch_created":
      return `Added the location ${str(d.branch)}`;
    case "settings.branch_updated":
      if (d.active === false) return `Closed ${str(d.branch)}`;
      if (d.active === true) return `Reopened ${str(d.branch)}`;
      return d.previousName ? `Renamed ${str(d.previousName)} to ${str(d.branch)}` : `Updated ${str(d.branch)}`;
    case "settings.company_updated":
      return "Updated the company details";
    case "settings.costing_method_changed":
      return `Changed stock costing from ${COSTING_LABEL[str(d.from) as CostingMethod] ?? str(d.from)} to ${COSTING_LABEL[str(d.to) as CostingMethod] ?? str(d.to)}`;
    case "settings.einvoice_saved":
      return d.enabled ? `Set e-invoicing on in ${str(d.mode)} mode, from ${str(d.appliesFrom)}` : "Set e-invoicing off";
    case "sales.einvoice_generated":
      return `Got ${str(d.mode) === "sandbox" ? "a sandbox " : "an "}IRN for ${str(d.kind)} ${str(d.number)} (ack ${str(d.ackNo)})`;
    case "sales.einvoice_cancelled":
      return `Cancelled the e-invoice of ${str(d.kind)} ${str(d.number)}: ${str(d.reason)}, ${str(d.remark)}`;
    case "settings.ewaybill_saved":
      return d.enabled ? `Set e-way bills on in ${str(d.mode)} mode, above ₹${str(d.threshold)}` : "Set e-way bills off";
    case "sales.ewaybill_generated":
    case "inventory.ewaybill_generated":
      return `Made ${str(d.mode) === "sandbox" ? "sandbox " : ""}e-way bill ${str(d.ewbNo)} for ${str(d.kind)} ${str(d.number)}${d.vehicleNo ? `, vehicle ${str(d.vehicleNo)}` : ""}`;
    case "sales.ewaybill_vehicle_updated":
    case "inventory.ewaybill_vehicle_updated":
      return `Changed the vehicle on e-way bill ${str(d.ewbNo)} (${str(d.kind)} ${str(d.number)}) to ${str(d.vehicleNo) || str(d.transMode)}: ${str(d.reason)}`;
    case "sales.ewaybill_cancelled":
    case "inventory.ewaybill_cancelled":
      return `Cancelled e-way bill ${str(d.ewbNo)} of ${str(d.kind)} ${str(d.number)}: ${str(d.reason)}, ${str(d.remark)}`;
    case "settings.modules_saved": {
      const changes = Object.entries((d.changes as Record<string, string>) ?? {})
        .map(([m, v]) => `${m} ${v}`)
        .join(", ");
      return `Changed modules: ${changes}`;
    }
    case "sales.invoice_created":
      return `Drafted an invoice for ${str(d.customer)}, ₹${formatAmount(str(d.total))}`;
    case "sales.invoice_updated":
      return `Edited the draft invoice for ${str(d.customer)}, now ₹${formatAmount(str(d.total))}`;
    case "sales.invoice_approved":
      return `Approved invoice ${str(d.number)} for ${str(d.customer)}, ₹${formatAmount(str(d.total))}`;
    case "sales.invoice_cancelled":
      return `Cancelled invoice ${str(d.number)} for ${str(d.customer)}: ${str(d.reason)}`;
    case "sales.invoice_deleted":
      return `Deleted a draft invoice for ${str(d.customer)}, ₹${formatAmount(str(d.total))}`;
    case "sales.invoice_printed":
      return `Printed invoice ${str(d.number)}${Number(d.copy) > 1 ? ` (copy ${str(d.copy)})` : ""}`;
    case "sales.invoices_exported":
      return `Exported ${str(d.rows)} invoice${d.rows === 1 ? "" : "s"} to a spreadsheet`;
    case "sales.customer_created":
      return `Added the customer ${str(d.customer)}`;
    case "sales.customer_updated":
      return d.previousName ? `Renamed the customer ${str(d.previousName)} to ${str(d.customer)}` : `Updated the customer ${str(d.customer)}`;
    case "purchase.bill_created":
      return `Booked invoice ${str(d.supplierInvoice)} of ${str(d.supplier)} as a draft bill, ₹${formatAmount(str(d.total))}`;
    case "purchase.bill_updated":
      return `Edited the draft bill for invoice ${str(d.supplierInvoice)} of ${str(d.supplier)}, now ₹${formatAmount(str(d.total))}`;
    case "purchase.bill_approved":
      return `Approved bill ${str(d.number)} for invoice ${str(d.supplierInvoice)} of ${str(d.supplier)}, ₹${formatAmount(str(d.total))}`;
    case "purchase.bill_cancelled":
      return `Cancelled bill ${str(d.number)} of ${str(d.supplier)}: ${str(d.reason)}`;
    case "purchase.bill_deleted":
      return `Deleted the draft bill for invoice ${str(d.supplierInvoice)} of ${str(d.supplier)}`;
    case "purchase.bill_printed":
      return `Printed bill ${str(d.number)}${Number(d.copy) > 1 ? ` (copy ${str(d.copy)})` : ""}`;
    case "purchase.bills_exported":
      return `Exported ${str(d.rows)} purchase bill${d.rows === 1 ? "" : "s"} to a spreadsheet`;
    case "purchase.supplier_created":
      return `Added the supplier ${str(d.supplier)}`;
    case "purchase.supplier_updated":
      return d.previousName ? `Renamed the supplier ${str(d.previousName)} to ${str(d.supplier)}` : `Updated the supplier ${str(d.supplier)}`;
    case "inventory.item_created":
      return `Added the item ${str(d.item)} (${str(d.code)})`;
    case "inventory.item_updated": {
      const changes = [
        d.previousName ? `renamed from ${str(d.previousName)}` : "",
        ...(["salePrice", "purchasePrice", "gstRate"] as const).map((key) => {
          const c = d[key] as { from?: string; to?: string } | undefined;
          const label = { salePrice: "sale price", purchasePrice: "purchase price", gstRate: "GST rate" }[key];
          return c ? `${label} ${key === "gstRate" ? `${c.from}% → ${c.to}%` : `₹${formatAmount(c.from)} → ₹${formatAmount(c.to)}`}` : "";
        }),
        d.active === false ? "marked inactive" : d.active === true ? "marked active" : "",
      ].filter(Boolean);
      return `Updated the item ${str(d.item)}${changes.length ? `: ${changes.join(", ")}` : ""}`;
    }
    case "inventory.items_exported":
      return `Exported ${str(d.rows)} item${d.rows === 1 ? "" : "s"} to a spreadsheet`;
    case "inventory.stock_exported":
      return `Exported stock on hand as of ${str(d.asOf)} (${str(d.rows)} item${d.rows === 1 ? "" : "s"})`;
    case "inventory.ledger_exported":
      return `Exported ${str(d.rows)} stock movement${d.rows === 1 ? "" : "s"} to a spreadsheet`;
    case "finance.account_created":
      return `Added the account ${str(d.code)} ${str(d.name)} under ${str(d.group)}`;
    case "finance.account_updated": {
      const c = (k: string) => d[k] as { from?: string; to?: string } | undefined;
      const changes = [
        c("codeChange") ? `code ${c("codeChange")?.from} → ${c("codeChange")?.to}` : "",
        c("nameChange") ? `renamed from ${c("nameChange")?.from}` : "",
        c("groupChange") ? `moved from ${c("groupChange")?.from} to ${c("groupChange")?.to}` : "",
        d.active === false ? "closed" : d.active === true ? "reopened" : "",
      ].filter(Boolean);
      return `Updated the account ${str(d.code)} ${str(d.name)}${changes.length ? `: ${changes.join(", ")}` : ""}`;
    }
    case "finance.accounts_exported":
      return `Exported the chart of accounts with balances as of ${str(d.asOf)}`;
    case "finance.ledger_exported":
      return `Exported the ledger of ${str(d.account)}${d.party ? ` for ${str(d.party)}` : ""}, ${str(d.from)} to ${str(d.to)}`;
    case "finance.journal_created":
      return `Drafted a journal voucher at ${str(d.branch)} for ₹${formatAmount(str(d.total))}`;
    case "finance.journal_updated":
      return `Edited the draft journal voucher at ${str(d.branch)} (₹${formatAmount(str(d.total))})`;
    case "finance.journal_approved":
      return `Approved journal ${str(d.number)} at ${str(d.branch)} for ₹${formatAmount(str(d.total))}`;
    case "finance.journal_cancelled":
      return `Cancelled journal ${str(d.number)}: ${str(d.reason)}`;
    case "finance.journal_deleted":
      return `Deleted a draft journal voucher at ${str(d.branch)}`;
    case "finance.journal_printed":
      return `Printed journal ${str(d.number)}${Number(d.copy) > 1 ? ` (copy ${str(d.copy)})` : ""}`;
    case "finance.journals_exported":
      return `Exported ${str(d.rows)} journal line${d.rows === 1 ? "" : "s"} to a spreadsheet`;
    case "finance.statement_exported":
      return `Exported the ${str(d.statement).toLowerCase()} (${str(d.period).toLowerCase()}, ${str(d.branch).toLowerCase()})`;
    case "hr.employee_created":
      return `Added the employee ${str(d.name)} (${str(d.code)})${d.salarySet ? " with pay" : ""}`;
    case "hr.employee_updated":
      return `Updated the employee ${str(d.name)} (${str(d.code)})${d.salaryChanged ? ", including pay" : ""}`;
    case "hr.employees_exported":
      return `Exported ${str(d.rows)} employee${d.rows === 1 ? "" : "s"} to a spreadsheet`;
    case "hr.employees_imported":
      return `Imported ${str(d.employees)} employee${d.employees === 1 ? "" : "s"} from a file`;
    case "hr.attendance_imported":
      return `Imported attendance from a file, ${str(d.from)} to ${str(d.to)} (${str(d.changed)} change${d.changed === 1 ? "" : "s"})`;
    case "hr.attendance_marked":
      return `Marked attendance for ${e.entityId ?? "a day"} (${str(d.changed)} change${d.changed === 1 ? "" : "s"})`;
    case "hr.leave_type_saved":
      return `Saved the leave type ${str(d.name)} (${str(d.code)})`;
    case "hr.leave_requested":
      return `Requested ${str(d.type)} for ${str(d.employee)}, ${str(d.from)} to ${str(d.to)} (${str(d.days)} days)`;
    case "hr.leave_approved":
      return `Approved ${str(d.type)} for ${str(d.employee)}`;
    case "hr.leave_rejected":
      return `Rejected ${str(d.type)} for ${str(d.employee)}`;
    case "hr.leave_cancelled":
      return `Cancelled ${str(d.was)} ${str(d.type)} of ${str(d.employee)}`;
    case "payroll.run_created":
      return `Made a draft payroll for ${str(d.month)} with ${str(d.employees)} payslip${d.employees === 1 ? "" : "s"}`;
    case "payroll.run_updated":
      return `Recalculated the draft payroll for ${str(d.month)}`;
    case "payroll.run_deleted":
      return `Deleted the draft payroll for ${str(d.month)}`;
    case "payroll.run_approved":
      return `Approved payroll ${str(d.number)} for ${str(d.month)}, net pay ₹${formatAmount(str(d.net))}`;
    case "payroll.run_cancelled":
      return `Cancelled payroll ${str(d.number)}: ${str(d.reason)}`;
    case "payroll.run_exported":
      return `Exported the bank sheet of a payroll (${str(d.rows)} employee${d.rows === 1 ? "" : "s"})`;
    case "payroll.ecr_exported":
      return `Downloaded the PF ECR file of a payroll (${str(d.rows)} member${d.rows === 1 ? "" : "s"})`;
    case "payroll.esi_exported":
      return `Downloaded the ESI contribution sheet of a payroll (${str(d.rows)} employee${d.rows === 1 ? "" : "s"})`;
    case "payroll.payslip_printed":
      return `Printed a payslip${Number(d.copy) > 1 ? ` (copy ${str(d.copy)})` : ""}`;
    case "payroll.settings_saved":
      return "Changed the payroll rules (PF, ESI and professional tax)";
    case "pos.session_opened":
      return `Opened cash session ${str(d.number)} with ₹${formatAmount(str(d.openingCash))} in the drawer`;
    case "pos.session_closed":
      return `Closed cash session ${str(d.number)}${Number(d.difference) === 0 ? ", drawer matched" : ` with a difference of ₹${formatAmount(str(d.difference))}`}`;
    case "pos.sale_created":
      return `Billed ${str(d.number)} at the counter for ₹${formatAmount(str(d.total))}`;
    case "pos.sale_cancelled":
      return `Cancelled counter bill ${str(d.number)}: ${str(d.reason)}`;
    case "pos.return_created":
      return `Took goods back on ${str(d.number)} against bill ${str(d.sale)} and paid back ₹${formatAmount(str(d.total))}`;
    case "pos.return_cancelled":
      return `Cancelled counter return ${str(d.number)}: ${str(d.reason)}`;
    case "pos.sale_printed":
      return `Printed the receipt of ${str(d.number)}${Number(d.copy) > 1 ? ` (copy ${str(d.copy)})` : ""}`;
    case "manufacturing.bom_created":
      return `Added bill of materials ${str(d.code)} (${str(d.name)})`;
    case "manufacturing.bom_updated":
      return `Changed bill of materials ${str(d.code)} (${str(d.name)})`;
    case "manufacturing.bom_deleted":
      return `Deleted bill of materials ${str(d.code)}`;
    case "manufacturing.production_order_created":
      return `Drafted a production order for ${str(d.qty)} with ${str(d.components)} component${d.components === 1 ? "" : "s"}`;
    case "manufacturing.production_order_updated":
      return `Edited a draft production order (${str(d.qty)} to make)`;
    case "manufacturing.production_order_deleted":
      return "Deleted a draft production order";
    case "manufacturing.production_order_completed":
      return `Completed production order ${str(d.number)} at a cost of ₹${formatAmount(str(d.cost))}`;
    case "manufacturing.production_order_cancelled":
      return `Cancelled production order ${str(d.number)}: ${str(d.reason)}`;
    case "manufacturing.production_order_printed":
      return `Printed a production order${Number(d.copy) > 1 ? ` (copy ${str(d.copy)})` : ""}`;
    case "master.uom_created":
      return `Added unit ${str(d.code)} (${str(d.name)}) for the whole group`;
    case "master.uom_updated":
    case "master.uom_deactivated":
    case "master.uom_reactivated": {
      const parts = unitChanges(e.action, d);
      return `Unit ${str(d.code)}: ${parts.length ? parts.join(" and ") : "saved"} for the whole group`;
    }
    default: {
      const m = /^inventory\.stock_(adjustment|transfer)_(created|updated|approved|cancelled|deleted|printed)$/.exec(e.action);
      if (m) {
        const noun = m[1];
        const where = d.toBranch ? `from ${str(d.branch)} to ${str(d.toBranch)}` : `at ${str(d.branch)}`;
        switch (m[2]) {
          case "created":
            return `Drafted a stock ${noun} ${where}${d.reason ? ` (${str(d.reason)})` : ""}`;
          case "updated":
            return `Edited the draft stock ${noun} ${where}`;
          case "approved":
            return `Approved stock ${noun} ${str(d.number)} ${where}`;
          case "cancelled":
            return `Cancelled stock ${noun} ${str(d.number)}: ${str(d.reason)}`;
          case "deleted":
            return `Deleted a draft stock ${noun} at ${str(d.branch)}`;
          case "printed":
            return `Printed stock ${noun} ${str(d.number)}${Number(d.copy) > 1 ? ` (copy ${str(d.copy)})` : ""}`;
        }
      }
      return e.action;
    }
  }
}

const isWarning = (a: string) => ["auth.login_failed", "auth.mfa_failed", "access.mfa_reset", "auth.refresh_token_reuse", "auth.password_reset_throttled", "access.user_disabled", "role.deleted", "sales.invoice_cancelled", "purchase.bill_cancelled", "inventory.stock_adjustment_cancelled", "inventory.stock_transfer_cancelled", "finance.journal_cancelled", "payroll.run_cancelled", "manufacturing.production_order_cancelled", "pos.sale_cancelled", "pos.return_cancelled"].includes(a);

export function AuditView() {
  const { companyId } = useCompany();
  const [kind, setKind] = useState<Kind>("");
  const [search, setSearch] = useState("");
  const q = useDeferredValue(search.trim());

  const log = useInfiniteQuery({
    queryKey: ["admin", companyId, "audit", kind, q],
    initialPageParam: 0,
    queryFn: ({ pageParam, signal }) => {
      const p = new URLSearchParams();
      if (pageParam) p.set("before", String(pageParam));
      if (kind) p.set("kind", kind);
      if (q) p.set("q", q);
      return api<AuditResponse>(`/c/${companyId}/admin/audit?${p}`, { signal });
    },
    getNextPageParam: (last) => last.nextBefore ?? undefined,
  });

  return (
    <AdminPage
      resource="admin.audit"
      title="Audit log"
      description="Every change to access, settings, sales, purchase, inventory and finance records in this company, and sign-ins of the people who work here. Entries cannot be edited or removed."
    >
      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b p-4 lg:flex-row lg:items-center lg:justify-between">
          <Segmented
            label="Kind"
            value={kind}
            onChange={setKind}
            options={[
              { value: "", label: "Everything" },
              { value: "auth", label: "Sign-ins" },
              { value: "access", label: "Access" },
              { value: "role", label: "Roles" },
              { value: "settings", label: "Settings" },
              { value: "sales", label: "Sales" },
              { value: "purchase", label: "Purchase" },
              { value: "inventory", label: "Inventory" },
              { value: "finance", label: "Finance" },
              { value: "hr", label: "HR" },
              { value: "payroll", label: "Payroll" },
              { value: "manufacturing", label: "Manufacturing" },
              { value: "pos", label: "Point of sale" },
              { value: "master", label: "Masters" },
            ]}
          />
          <div className="relative lg:w-80">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input aria-label="Search the log" placeholder="Search people, roles, branches…" className="h-9 pl-9" value={search} onChange={(e) => setSearch(e.target.value)} />
          </div>
        </div>
        <div className={cn("transition-opacity", log.isFetching && !log.isFetchingNextPage && "opacity-60")}>
          <Loaded query={log} rows={8}>
            {(data) => {
              const entries = data.pages.flatMap((p) => p.entries);
              if (entries.length === 0)
                return (
                  <EmptyState icon={<ScrollText />} title="Nothing found">
                    {q || kind ? "Try another search or kind." : "Nothing has happened here yet."}
                  </EmptyState>
                );
              return (
                <>
                  <ol className="divide-y">
                    {entries.map((e) => (
                      <AuditItem key={e.id} e={e} />
                    ))}
                  </ol>
                  <div className="flex items-center justify-between border-t px-4 py-3 text-[0.8125rem] text-muted-foreground">
                    <span>{entries.length} entries shown</span>
                    {log.hasNextPage && (
                      <Button variant="outline" size="sm" loading={log.isFetchingNextPage} onClick={() => log.fetchNextPage()}>
                        Load older entries
                      </Button>
                    )}
                  </div>
                </>
              );
            }}
          </Loaded>
        </div>
      </Card>
    </AdminPage>
  );
}

function AuditItem({ e }: { e: AuditEntry }) {
  const [open, setOpen] = useState(false);
  const kind = e.action.split(".")[0] as keyof typeof KIND_ICON;
  const Icon = KIND_ICON[kind] ?? ScrollText;
  const warn = isWarning(e.action);
  const details = Object.entries(e.details ?? {});
  return (
    <li>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
        className="flex w-full items-start gap-3 px-4 py-3 text-left transition-colors hover:bg-hover/50 focus-visible:bg-hover/50 focus-visible:outline-none"
      >
        <span className={cn("mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-full", warn ? "bg-destructive/10 text-destructive" : "bg-muted text-muted-foreground")}>
          <Icon className="size-4" />
        </span>
        <span className="min-w-0 flex-1">
          <span className="block text-sm">
            <span className="font-medium">{e.userName ?? "Someone not signed in"}</span>
            <span className="text-muted-foreground"> · </span>
            {describe(e)}
          </span>
          <span className="mt-0.5 flex flex-wrap items-center gap-x-2 text-[0.75rem] text-muted-foreground">
            <time dateTime={e.at} title={formatIST(e.at)}>
              {timeAgo(e.at)}
            </time>
            {e.ip && (
              <span className="flex items-center gap-1">
                <Globe className="size-3" />
                {e.ip}
              </span>
            )}
            {warn && <Badge tone="danger">Check</Badge>}
          </span>
        </span>
        <ChevronDown className={cn("mt-1.5 size-4 shrink-0 text-muted-foreground transition-transform", open && "rotate-180")} />
      </button>
      {open && (
        <dl className="mx-4 mb-3 ml-15 grid gap-x-4 gap-y-1 rounded-lg bg-muted/50 p-3 text-[0.8125rem] sm:grid-cols-[9rem_minmax(0,1fr)]">
          <dt className="text-muted-foreground">When</dt>
          <dd>{formatIST(e.at)}</dd>
          {e.result && e.result !== "success" && (
            <>
              <dt className="text-muted-foreground">Result</dt>
              <dd>{e.result === "failed" ? "Failed" : e.result === "refused" ? "Refused" : "Unknown (historical)"}</dd>
            </>
          )}
          {e.requestId && (
            <>
              <dt className="text-muted-foreground">Request</dt>
              <dd className="font-mono text-[0.75rem]">{e.requestId}</dd>
            </>
          )}
          <dt className="text-muted-foreground">Who</dt>
          <dd>{e.userEmail ?? "—"}</dd>
          <dt className="text-muted-foreground">Event</dt>
          <dd className="font-mono text-[0.75rem]">{e.action}</dd>
          {details.map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-muted-foreground">{k}</dt>
              <dd className="break-words">{typeof v === "object" ? JSON.stringify(v) : String(v)}</dd>
            </div>
          ))}
          {e.userAgent && (
            <>
              <dt className="text-muted-foreground">Browser</dt>
              <dd className="break-words text-muted-foreground">{e.userAgent}</dd>
            </>
          )}
        </dl>
      )}
    </li>
  );
}

/** The words for one audit entry, for tests. */
export { describe as auditEntryText };
