"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Plus, RotateCcw, Save, X } from "lucide-react";
import { toast } from "sonner";
import { formatAmount, usePayroll, usePeopleCall, type PayrollSettings, type PTRule, type SettingsResponse } from "@/lib/hr";
import { STATES } from "@/lib/documents";
import { Button } from "@/components/ui/button";
import { Alert, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { Select } from "@/components/ui/controls";
import { useCompany } from "@/components/shell/context";
import { fieldErrors, formatDate, formError, Loaded, PayrollPage } from "@/components/hr/shared";

export function PayrollSettingsView() {
  const { href } = useCompany();
  const data = usePayroll<SettingsResponse>("settings");
  return (
    <PayrollPage
      resource="payroll.run"
      title="Payroll rules"
      crumbs={[{ label: "Payroll runs", href: href("payroll/runs") }, { label: "Rules" }]}
      description="Provident fund, ESI and state-wise professional tax rates used for every payroll run of this company. They start at the usual Indian rates; change them when the law or your state's rules change."
    >
      <Loaded query={data} rows={8}>
        {(d) => <SettingsForm key={d.updatedAt ?? "default"} d={d} />}
      </Loaded>
    </PayrollPage>
  );
}

function SettingsForm({ d }: { d: SettingsResponse }) {
  const { call, refresh } = usePeopleCall("payroll");
  const [s, setS] = useState<PayrollSettings>(d.settings);
  const edit = d.can.edit;
  const save = useMutation({
    mutationFn: () =>
      call("settings", "PUT", {
        ...s,
        ptRules: s.ptRules.map((r) => ({
          ...r,
          slabs: r.slabs.map((x, i) => ({ ...x, upTo: i === r.slabs.length - 1 || !x.upTo?.trim() ? null : x.upTo })),
        })),
      }),
    onSuccess: () => {
      toast.success("Payroll rules saved. New and recalculated runs use them.");
      refresh();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, Object.keys(errors).filter((k) => k !== "ptRules"));
  const set = (k: keyof PayrollSettings) => (e: React.ChangeEvent<HTMLInputElement>) => setS((x) => ({ ...x, [k]: e.target.value }));
  const num = (k: keyof PayrollSettings, label: string, hint?: string, suffix?: string) => (
    <Field label={label} htmlFor={`ps-${k}`} error={errors[k]} hint={hint}>
      <div className="relative">
        <Input
          id={`ps-${k}`}
          inputMode="decimal"
          className="pr-8 text-right tabular-nums"
          disabled={!edit}
          value={s[k] as string}
          aria-invalid={!!errors[k]}
          onChange={set(k)}
        />
        {suffix && <span className="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-sm text-muted-foreground">{suffix}</span>}
      </div>
    </Field>
  );

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        save.mutate();
      }}
    >
      {!edit && <Alert>Changing these rules needs the right to edit payroll runs for the whole company.</Alert>}
      {general && <Alert tone="error">{general}</Alert>}
      <div className="grid gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader title="Provident fund (PF)" />
          <CardBody className="grid gap-4 sm:grid-cols-3">
            {num("pfEmployeePct", "Employee share", "Cut from pay.", "%")}
            {num("pfEmployerPct", "Employer share", "Paid on top.", "%")}
            {num("pfWageCeiling", "Wage ceiling", "PF on basic up to this.", "₹")}
          </CardBody>
        </Card>
        <Card>
          <CardHeader title="Employees' State Insurance (ESI)" />
          <CardBody className="grid gap-4 sm:grid-cols-3">
            {num("esiEmployeePct", "Employee share", "Rounded up to the rupee.", "%")}
            {num("esiEmployerPct", "Employer share", undefined, "%")}
            {num("esiWageLimit", "Gross limit", "Only for monthly gross up to this.", "₹")}
          </CardBody>
        </Card>
      </div>
      <Card>
        <CardHeader title="Professional tax (PT)" />
        <CardBody className="space-y-4">
          <p className="text-[0.8125rem] text-muted-foreground">
            One rule for each state. An employee pays by the rule of the state their branch is in (from the branch address, else the company GSTIN). A branch in a
            state with no rule deducts no PT, and the payroll run says so.
          </p>
          {errors.ptRules && <Alert tone="error">{errors.ptRules}</Alert>}
          {s.ptRules.map((r, i) => (
            <RuleEditor
              key={i}
              i={i}
              rule={r}
              edit={edit}
              errors={errors}
              taken={s.ptRules.filter((_, j) => j !== i).map((x) => x.state)}
              onChange={(next) => setS((x) => ({ ...x, ptRules: x.ptRules.map((y, j) => (j === i ? next : y)) }))}
              onRemove={() => setS((x) => ({ ...x, ptRules: x.ptRules.filter((_, j) => j !== i) }))}
            />
          ))}
          {edit && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() =>
                setS((x) => ({
                  ...x,
                  ptRules: [
                    ...x.ptRules,
                    { state: "", basis: "yearly", schedule: "monthly", month: 0, slabs: [{ upTo: null, amount: "0", february: "0" }] },
                  ],
                }))
              }
            >
              <Plus />
              Add a state
            </Button>
          )}
        </CardBody>
      </Card>
      <Card className="p-4 text-[0.8125rem] text-muted-foreground">
        TDS on salary follows each employee&apos;s tax regime, set on their record. Under the new or old regime, each payroll run estimates the year&apos;s tax on
        the salary paid so far this financial year, this month&apos;s and the months left, and deducts what is still to pay spread over the months left. Under
        the old regime the employee&apos;s declared deductions and professional tax are taken off first. A fixed monthly amount is deducted as typed.
      </Card>
      {edit && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className="text-[0.8125rem] text-muted-foreground">{d.updatedAt ? `Last saved ${formatDate(d.updatedAt)}.` : "Using the standard rates; not saved yet."}</p>
          <div className="flex gap-2">
            <Button type="button" variant="ghost" onClick={() => setS(d.defaults)}>
              <RotateCcw />
              Standard rates
            </Button>
            <Button type="submit" loading={save.isPending}>
              <Save />
              Save rules
            </Button>
          </div>
        </div>
      )}
    </form>
  );
}

const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

const PT_STATES = STATES.filter((x) => x.code !== "96" && x.code !== "97");

function RuleEditor({
  i,
  rule: r,
  edit,
  errors,
  taken,
  onChange,
  onRemove,
}: {
  i: number;
  rule: PTRule;
  edit: boolean;
  errors: Record<string, string>;
  taken: string[];
  onChange: (r: PTRule) => void;
  onRemove: () => void;
}) {
  const key = `ptRules.${i}`;
  const monthly = r.basis === "monthly";
  const err = (k: string) => errors[`${key}.${k}`];
  const slab = (j: number, k: "upTo" | "amount" | "february", v: string) =>
    onChange({ ...r, slabs: r.slabs.map((sl, n) => (n === j ? { ...sl, [k]: v } : sl)) });
  const cols = monthly ? "grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)_2rem]" : "grid-cols-[minmax(0,1fr)_minmax(0,1fr)_2rem]";
  return (
    <div className="space-y-3 rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-end gap-3">
        <Field label="State" htmlFor={`${key}-state`} error={err("state")}>
          <Select id={`${key}-state`} className="w-56" disabled={!edit} value={r.state} onChange={(e) => onChange({ ...r, state: e.target.value })}>
            <option value="">Choose a state</option>
            {PT_STATES.filter((x) => x.code === r.state || !taken.includes(x.code)).map((x) => (
              <option key={x.code} value={x.code}>
                {x.name}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Slabs go by" htmlFor={`${key}-basis`} error={err("basis")}>
          <Select
            id={`${key}-basis`}
            className="w-56"
            disabled={!edit}
            value={r.basis}
            onChange={(e) => {
              const basis = e.target.value as PTRule["basis"];
              onChange({ ...r, basis, schedule: basis === "yearly" ? r.schedule || "monthly" : "", month: basis === "yearly" ? r.month : 0 });
            }}
          >
            <option value="yearly">Yearly salary (tax a year)</option>
            <option value="monthly">Month&apos;s earned gross (tax a month)</option>
          </Select>
        </Field>
        {!monthly && (
          <Field label="Take the yearly tax" htmlFor={`${key}-schedule`} error={err("schedule")}>
            <Select
              id={`${key}-schedule`}
              className="w-56"
              disabled={!edit}
              value={r.schedule}
              onChange={(e) => onChange({ ...r, schedule: e.target.value as PTRule["schedule"], month: e.target.value === "once" ? r.month || 11 : 0 })}
            >
              <option value="monthly">In equal monthly parts</option>
              <option value="once">All in one month</option>
            </Select>
          </Field>
        )}
        {!monthly && r.schedule === "once" && (
          <Field label="Month" htmlFor={`${key}-month`} error={err("month")}>
            <Select id={`${key}-month`} className="w-40" disabled={!edit} value={String(r.month)} onChange={(e) => onChange({ ...r, month: Number(e.target.value) })}>
              {MONTHS.map((m, n) => (
                <option key={m} value={n + 1}>
                  {m}
                </option>
              ))}
            </Select>
          </Field>
        )}
        {edit && (
          <Button type="button" variant="ghost" size="sm" className="ml-auto" onClick={onRemove}>
            <X />
            Remove state
          </Button>
        )}
      </div>
      <p className="text-[0.8125rem] text-muted-foreground">
        {monthly
          ? "Slabs by the month's earned gross; some states charge a different amount in February."
          : r.schedule === "once"
            ? "Slabs by the yearly salary (monthly salary times 12). The whole year's tax is cut in the month chosen."
            : "Slabs by the yearly salary (monthly salary times 12). The year's tax is cut in 12 equal parts, rounded to the rupee; March takes what is left."}{" "}
        The last slab covers every higher salary.
      </p>
      {errors[`${key}.slabs`] && <Alert tone="error">{errors[`${key}.slabs`]}</Alert>}
      <div className="space-y-2">
        <div className={`grid ${cols} gap-2 text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground`}>
          <span>{monthly ? "Gross up to (₹)" : "Yearly salary up to (₹)"}</span>
          <span className="text-right">{monthly ? "Tax a month (₹)" : "Tax a year (₹)"}</span>
          {monthly && <span className="text-right">In February (₹)</span>}
          <span />
        </div>
        {r.slabs.map((sl, j) => {
          const last = j === r.slabs.length - 1;
          const prev = j > 0 ? r.slabs[j - 1].upTo : null;
          const e = (k: string) => errors[`${key}.slabs.${j}.${k}`];
          return (
            <div key={j} className={`grid ${cols} items-start gap-2`}>
              <div>
                {last ? (
                  <p className="flex h-9 items-center text-sm text-muted-foreground">{prev ? `Above ${formatAmount(prev)}` : "Any salary"}</p>
                ) : (
                  <Input
                    aria-label={`Slab ${j + 1} upper limit`}
                    inputMode="decimal"
                    className="text-right tabular-nums"
                    disabled={!edit}
                    value={sl.upTo ?? ""}
                    aria-invalid={!!e("upTo")}
                    onChange={(ev) => slab(j, "upTo", ev.target.value)}
                  />
                )}
                {e("upTo") && <p className="mt-1 text-[0.75rem] text-destructive">{e("upTo")}</p>}
              </div>
              {(monthly ? (["amount", "february"] as const) : (["amount"] as const)).map((k) => (
                <div key={k}>
                  <Input
                    aria-label={`Slab ${j + 1} ${k === "amount" ? "tax" : "February tax"}`}
                    inputMode="decimal"
                    className="text-right tabular-nums"
                    disabled={!edit}
                    value={sl[k]}
                    aria-invalid={!!e(k)}
                    onChange={(ev) => slab(j, k, ev.target.value)}
                  />
                  {e(k) && <p className="mt-1 text-[0.75rem] text-destructive">{e(k)}</p>}
                </div>
              ))}
              {edit && r.slabs.length > 1 ? (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  aria-label={`Remove slab ${j + 1}`}
                  onClick={() => onChange({ ...r, slabs: r.slabs.filter((_, n) => n !== j) })}
                >
                  <X className="text-muted-foreground" />
                </Button>
              ) : (
                <span />
              )}
            </div>
          );
        })}
      </div>
      {edit && (
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            const slabs = [...r.slabs];
            slabs.splice(Math.max(slabs.length - 1, 0), 0, { upTo: "", amount: "0", february: "0" });
            onChange({ ...r, slabs });
          }}
        >
          <Plus />
          Add slab
        </Button>
      )}
    </div>
  );
}
