"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { History, Pencil, Plus, Search, Users } from "lucide-react";
import { toast } from "sonner";
import { formatAmount, STATES, stateName, useSales, useSalesCall, type Address, type Customer, type CustomersResponse } from "@/lib/sales";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState, FormDialog, Select, Switch, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { fieldErrors, formError, Loaded, Pager, SalesPage, Segmented, useDebounced } from "./shared";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";
import { CustomerImportButton } from "./customer-import";
import { ListDateFilter } from "@/components/documents/list-dates";
import { resolveListDates } from "@/lib/list-dates";
import { MasterHistoryDialog, type MasterHistoryEntry } from "@/components/documents/master-history";
import { ChangedCell, ChangedHead } from "@/components/documents/list-columns";
import { fieldsOn, labelOf, liveFields } from "@/lib/fields";
import { OrderedFields } from "@/components/documents/ordered-fields";

type StatusFilter = "active" | "inactive" | "all";

export function CustomersView() {
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState<StatusFilter>("active");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState("50");
  const [range, setRange] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const q = useDebounced(search.trim());
  const dates = resolveListDates({ range, from, to });
  const params = new URLSearchParams({ q, status, page: String(page), pageSize, from: dates.from, to: dates.to });
  const list = useSales<CustomersResponse>(`customers?${params}`, { keepPrevious: true });
  const [editing, setEditing] = useState<Customer | "new" | null>(null);
  const [history, setHistory] = useState<Customer | null>(null);
  const historyQuery = useSales<{ history: MasterHistoryEntry[] }>(history ? `customers/${history.id}/history` : "customers", { enabled: !!history });

  return (
    <SalesPage
      resource="sales.customer"
      root="Party Masters"
      title="Customers"
      description="Who you bill. The state of a customer decides whether an invoice carries CGST and SGST or IGST."
      actions={
        <>
          {list.data?.canImport && <CustomerImportButton />}
          {list.data?.canCreate && (
            <Button onClick={() => setEditing("new")}>
              <Plus />
              Add customer
            </Button>
          )}
        </>
      }
    >
      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b p-4 sm:flex-row sm:items-center">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              aria-label="Search customers"
              placeholder="Search by name, code, GSTIN or phone…"
              className="h-9 pl-9"
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setPage(1);
              }}
            />
          </div>
          <Segmented
            label="Status"
            value={status}
            onChange={(v) => {
              setStatus(v);
              setPage(1);
            }}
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
        <Loaded query={list}>
          {(data) =>
            data.items.length === 0 ? (
              <EmptyState icon={<Users />} title={q ? "No customer matches your search" : "No customers here yet"}>
                {!q && data.canCreate && "Add your first customer to start raising invoices."}
              </EmptyState>
            ) : (
              <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                <Table>
                  <THead>
                    <tr>
                      {fieldsOn(liveFields("customers"), "list").map((f) => (
                        <TH key={f.key} data-field={f.key} className={f.key === "credit" || f.key === "approvedInvoices" ? "text-right" : undefined}>
                          {f.label}
                        </TH>
                      ))}
                      <ChangedHead />
                      <TH className="w-12">
                        <span className="sr-only">Edit</span>
                      </TH>
                    </tr>
                  </THead>
                  <tbody>
                    {data.items.map((c) => (
                      <TR key={c.id} className={cn(!c.isActive && "text-muted-foreground")}>
                        {fieldsOn(liveFields("customers"), "list").map((f) => {
                          if (f.key === "customer") {
                            return (
                              <TD key={f.key}>
                                <div className="font-medium">{c.name}</div>
                                <div className="text-[0.75rem] text-muted-foreground">
                                  <code>{c.code}</code>
                                  {c.address.city && ` · ${c.address.city}`}
                                  {c.phone && ` · ${c.phone}`}
                                </div>
                              </TD>
                            );
                          }
                          if (f.key === "gstin") {
                            return (
                              <TD key={f.key}>
                                {c.gstin ? <code className="text-[0.8125rem]">{c.gstin}</code> : <Badge tone="neutral">Unregistered</Badge>}
                              </TD>
                            );
                          }
                          if (f.key === "state") return <TD key={f.key} className="text-[0.8125rem]">{c.state}</TD>;
                          if (f.key === "credit") {
                            return <TD key={f.key} className="text-right tabular-nums">{c.creditDays ? `${c.creditDays} days` : "Cash"}</TD>;
                          }
                          if (f.key === "approvedInvoices") {
                            return (
                              <TD key={f.key} className="text-right tabular-nums">
                                {c.invoices > 0 ? (
                                  <>
                                    <div>₹{formatAmount(c.billed)}</div>
                                    <div className="text-[0.75rem] text-muted-foreground">
                                      {c.invoices} invoice{c.invoices === 1 ? "" : "s"}
                                    </div>
                                  </>
                                ) : (
                                  "—"
                                )}
                              </TD>
                            );
                          }
                          if (f.key === "status") {
                            return (
                              <TD key={f.key}>
                                <Badge tone={c.isActive ? "success" : "outline"}>{c.isActive ? "Active" : "Inactive"}</Badge>
                              </TD>
                            );
                          }
                          throw new Error(`missing renderer ${f.key}`);
                        })}
                        <ChangedCell by={c.updatedBy} at={c.updatedAt} createdBy={c.createdBy} createdAt={c.createdAt} />
                        <TD>
                          <Button variant="ghost" size="icon-sm" aria-label={`History of ${c.code}`} onClick={() => setHistory(c)}>
                            <History className="text-muted-foreground" />
                          </Button>
                          {data.canEdit && (
                            <Button variant="ghost" size="icon-sm" aria-label={`Edit ${c.name}`} onClick={() => setEditing(c)}>
                              <Pencil className="text-muted-foreground" />
                            </Button>
                          )}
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
      {editing && <CustomerDialog customer={editing === "new" ? null : editing} onClose={() => setEditing(null)} />}
      {history && <MasterHistoryDialog title={`History of ${history.code}`} history={historyQuery.data?.history} onClose={() => setHistory(null)} />}
    </SalesPage>
  );
}

export type PickedCustomer = Pick<Customer, "id" | "code" | "name" | "gstin" | "stateCode" | "state" | "address" | "email" | "phone" | "creditDays">;

const emptyAddress: Address = { line1: "", line2: "", city: "", postalCode: "" };
const GSTIN = /^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$/;

export function CustomerDialog({
  customer,
  onClose,
  onSaved,
}: {
  customer: Customer | null;
  onClose: () => void;
  onSaved?: (c: PickedCustomer) => void;
}) {
  const { call, refresh } = useSalesCall();
  const identity = useRequestIdentity();
  const [code, setCode] = useState(customer?.code ?? "");
  const [name, setName] = useState(customer?.name ?? "");
  const [gstin, setGstin] = useState(customer?.gstin ?? "");
  const [stateCode, setStateCode] = useState(customer?.stateCode ?? "");
  const [address, setAddress] = useState<Address>({ ...emptyAddress, ...customer?.address });
  const [email, setEmail] = useState(customer?.email ?? "");
  const [phone, setPhone] = useState(customer?.phone ?? "");
  const [creditDays, setCreditDays] = useState(String(customer?.creditDays ?? 30));
  const [creditLimit, setCreditLimit] = useState(customer?.creditLimit ?? "");
  const [creditBlocked, setCreditBlocked] = useState(!!customer?.creditBlocked);
  const [creditBlockReason, setCreditBlockReason] = useState("");
  const [overrideReason, setOverrideReason] = useState("");
  const [isActive, setIsActive] = useState(customer?.isActive ?? true);

  const save = useMutation({
    mutationFn: () => {
      const body = { name, gstin, stateCode, address, email, phone, creditDays: Number(creditDays) || 0, creditLimit, creditBlocked, creditBlockReason };
      if (!customer) assertRequestIdentity(true, identity.key);
      return customer
        ? call<void>(`customers/${customer.id}`, "PUT", { ...body, isActive }).then(() => ({ id: customer.id }))
        : call<{ id: string }>("customers", "POST", { ...body, code }, { "Idempotency-Key": identity.key });
    },
    onSuccess: ({ id }) => {
      toast.success(customer ? `${name} saved.` : `${name} added.`);
      refresh();
      onSaved?.({ id, code: customer?.code ?? code, name, gstin, stateCode, state: stateName(stateCode), address, email, phone, creditDays: Number(creditDays) || 0 });
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, [
    "code", "name", "gstin", "stateCode", "email", "phone", "creditDays", "address.line1", "address.line2", "address.city", "address.postalCode",
  ]);
  const addr = (k: keyof Address) => (e: React.ChangeEvent<HTMLInputElement>) => setAddress((a) => ({ ...a, [k]: e.target.value }));
  const gstinState = GSTIN.test(gstin) ? gstin.slice(0, 2) : null;

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={customer ? `Edit ${customer.name}` : "Add a customer"}
      className="max-w-xl"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="customer-form" type="submit" loading={save.isPending}>
            {customer ? "Save" : "Add customer"}
          </Button>
        </>
      }
    >
      <form
        id="customer-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <OrderedFields
          defs={liveFields("customers")}
          wrapGroup={(group, children) => {
            if (group === "identity") return <div className="grid gap-4 sm:grid-cols-[9rem_minmax(0,1fr)]">{children}</div>;
            if (group === "tax" || group === "place") return <div className="grid gap-4 sm:grid-cols-2">{children}</div>;
            if (group === "contact") return <div className="grid gap-4 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_8rem]">{children}</div>;
            return <>{children}</>;
          }}
          render={{
            code: () => (
              <Field label={labelOf(liveFields("customers"), "code")} htmlFor="cu-code" error={errors.code} hint={customer ? "Fixed" : "Blank for the next number"}>
                <Input
                  id="cu-code"
                  className="font-mono uppercase"
                  maxLength={20}
                  disabled={!!customer}
                  placeholder="C0008"
                  value={code}
                  aria-invalid={!!errors.code}
                  onChange={(e) => setCode(e.target.value.toUpperCase())}
                />
              </Field>
            ),
            name: () => (
              <Field label={labelOf(liveFields("customers"), "name")} htmlFor="cu-name" error={errors.name}>
                <Input id="cu-name" required maxLength={120} autoFocus value={name} aria-invalid={!!errors.name} onChange={(e) => setName(e.target.value)} />
              </Field>
            ),
            gstin: () => (
              <Field label={labelOf(liveFields("customers"), "gstin")} htmlFor="cu-gstin" error={errors.gstin} hint="Leave blank for an unregistered buyer.">
                <Input
                  id="cu-gstin"
                  className="font-mono uppercase"
                  maxLength={15}
                  placeholder="27AABCS1234F1ZR"
                  value={gstin}
                  aria-invalid={!!errors.gstin}
                  onChange={(e) => {
                    const v = e.target.value.toUpperCase().replace(/\s/g, "");
                    setGstin(v);
                    if (GSTIN.test(v) && stateName(v.slice(0, 2))) setStateCode(v.slice(0, 2));
                  }}
                />
              </Field>
            ),
            state: () => (
              <Field
                label={labelOf(liveFields("customers"), "state")}
                htmlFor="cu-state"
                error={errors.stateCode}
                hint={gstinState ? "Taken from the GSTIN." : "Of the billing address."}
              >
                <Select
                  id="cu-state"
                  required
                  value={stateCode}
                  disabled={!!gstinState}
                  aria-invalid={!!errors.stateCode}
                  onChange={(e) => setStateCode(e.target.value)}
                >
                  <option value="" disabled>
                    Choose…
                  </option>
                  {STATES.map((s) => (
                    <option key={s.code} value={s.code}>
                      {s.code} · {s.name}
                    </option>
                  ))}
                </Select>
              </Field>
            ),
            address: () => (
              <>
                <Field label={labelOf(liveFields("customers"), "address")} htmlFor="cu-line1" error={errors["address.line1"]}>
                  <Input id="cu-line1" placeholder="Building and street" maxLength={120} value={address.line1} onChange={addr("line1")} />
                </Field>
                <Input aria-label="Address line 2" placeholder="Area or landmark (optional)" maxLength={120} value={address.line2} onChange={addr("line2")} />
              </>
            ),
            city: () => (
              <Field label={labelOf(liveFields("customers"), "city")} htmlFor="cu-city" error={errors["address.city"]}>
                <Input id="cu-city" maxLength={120} value={address.city} onChange={addr("city")} />
              </Field>
            ),
            pin: () => (
              <Field label={labelOf(liveFields("customers"), "pin")} htmlFor="cu-pin" error={errors["address.postalCode"]}>
                <Input id="cu-pin" maxLength={10} value={address.postalCode} onChange={addr("postalCode")} />
              </Field>
            ),
            email: () => (
              <Field label={labelOf(liveFields("customers"), "email")} htmlFor="cu-email" error={errors.email}>
                <Input id="cu-email" type="email" maxLength={120} value={email} aria-invalid={!!errors.email} onChange={(e) => setEmail(e.target.value)} />
              </Field>
            ),
            phone: () => (
              <Field label={labelOf(liveFields("customers"), "phone")} htmlFor="cu-phone" error={errors.phone}>
                <Input id="cu-phone" type="tel" maxLength={20} value={phone} aria-invalid={!!errors.phone} onChange={(e) => setPhone(e.target.value)} />
              </Field>
            ),
            creditDays: () => (
              <Field label={labelOf(liveFields("customers"), "creditDays")} htmlFor="cu-credit" error={errors.creditDays}>
                <Input
                  id="cu-credit"
                  type="number"
                  min={0}
                  max={365}
                  value={creditDays}
                  aria-invalid={!!errors.creditDays}
                  onChange={(e) => setCreditDays(e.target.value)}
                />
              </Field>
            ),
            creditLimit: () => (
              <Field label={labelOf(liveFields("customers"), "creditLimit")} htmlFor="cu-limit" error={errors.creditLimit}>
                <Input id="cu-limit" value={creditLimit} aria-invalid={!!errors.creditLimit} onChange={(e) => setCreditLimit(e.target.value)} />
              </Field>
            ),
            creditBlocked: () => (
              <Field label={labelOf(liveFields("customers"), "creditBlocked")} htmlFor="cu-block" error={errors.creditBlockReason}>
                <Switch id="cu-block" checked={creditBlocked} onCheckedChange={setCreditBlocked} />
                {creditBlocked && <Input id="cu-block-reason" className="mt-2" value={creditBlockReason} placeholder="Reason" onChange={(e) => setCreditBlockReason(e.target.value)} />}
              </Field>
            ),
          }}
        />
        {customer && (
          <div className="flex items-start justify-between gap-4 rounded-lg border p-3">
            <div>
              <label htmlFor="cu-active" className="text-sm font-medium">
                Active
              </label>
              <p className="text-[0.8125rem] text-muted-foreground">An inactive customer keeps their invoices but cannot be billed again.</p>
            </div>
            <Switch id="cu-active" checked={isActive} onCheckedChange={setIsActive} />
          </div>
        )}
        {customer && (
          <div className="mt-3 flex gap-2">
            <Input value={overrideReason} placeholder="One-bill override reason" onChange={(e) => setOverrideReason(e.target.value)} />
            <Button type="button" variant="outline" onClick={() => call(`customers/${customer.id}/credit-override`, "POST", { reason: overrideReason }).then(() => toast.success("One bill may be posted.")).catch((e) => toast.error(formError(e, [])))}>
              Allow one bill
            </Button>
          </div>
        )}
      </form>
    </FormDialog>
  );
}
