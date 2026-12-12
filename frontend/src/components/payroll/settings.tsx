"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Plus, RotateCcw, Save, X } from "lucide-react";
import { toast } from "sonner";
import { formatAmount, usePayroll, usePeopleCall, type PayrollSettings, type SettingsResponse } from "@/lib/hr";
import { Button } from "@/components/ui/button";
import { Alert, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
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
      description="Provident fund, ESI and professional tax rates used for every payroll run of this company. They start at the usual Indian rates; change them when the law or your state's rules change."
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
        ptSlabs: s.ptSlabs.map((x, i) => ({ ...x, upTo: i === s.ptSlabs.length - 1 || !x.upTo?.trim() ? null : x.upTo })),
      }),
    onSuccess: () => {
      toast.success("Payroll rules saved. New and recalculated runs use them.");
      refresh();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, Object.keys(errors).filter((k) => k !== "ptSlabs"));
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
  const slab = (i: number, k: "upTo" | "amount" | "february", v: string) =>
    setS((x) => ({ ...x, ptSlabs: x.ptSlabs.map((sl, j) => (j === i ? { ...sl, [k]: v } : sl)) }));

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
          <Field label="State" htmlFor="ps-ptState" error={errors.ptState}>
            <Input id="ps-ptState" className="max-w-xs" maxLength={60} disabled={!edit} value={s.ptState} onChange={set("ptState")} />
          </Field>
          <p className="text-[0.8125rem] text-muted-foreground">
            Slabs by the month&apos;s earned gross. The last slab covers every higher salary. Some states charge a different amount in February.
          </p>
          {errors.ptSlabs && <Alert tone="error">{errors.ptSlabs}</Alert>}
          <div className="space-y-2">
            <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)_2rem] gap-2 text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">
              <span>Gross up to (₹)</span>
              <span className="text-right">Tax a month (₹)</span>
              <span className="text-right">In February (₹)</span>
              <span />
            </div>
            {s.ptSlabs.map((sl, i) => {
              const last = i === s.ptSlabs.length - 1;
              const prev = i > 0 ? s.ptSlabs[i - 1].upTo : null;
              return (
                <div key={i} className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)_2rem] items-start gap-2">
                  <div>
                    {last ? (
                      <p className="flex h-9 items-center text-sm text-muted-foreground">
                        {prev ? `Above ${formatAmount(prev)}` : "Any gross"}
                      </p>
                    ) : (
                      <Input
                        aria-label={`Slab ${i + 1} upper limit`}
                        inputMode="decimal"
                        className="text-right tabular-nums"
                        disabled={!edit}
                        value={sl.upTo ?? ""}
                        aria-invalid={!!errors[`ptSlabs.${i}.upTo`]}
                        onChange={(e) => slab(i, "upTo", e.target.value)}
                      />
                    )}
                    {errors[`ptSlabs.${i}.upTo`] && <p className="mt-1 text-[0.75rem] text-destructive">{errors[`ptSlabs.${i}.upTo`]}</p>}
                  </div>
                  {(["amount", "february"] as const).map((k) => (
                    <div key={k}>
                      <Input
                        aria-label={`Slab ${i + 1} ${k === "amount" ? "tax" : "February tax"}`}
                        inputMode="decimal"
                        className="text-right tabular-nums"
                        disabled={!edit}
                        value={sl[k]}
                        aria-invalid={!!errors[`ptSlabs.${i}.${k}`]}
                        onChange={(e) => slab(i, k, e.target.value)}
                      />
                      {errors[`ptSlabs.${i}.${k}`] && <p className="mt-1 text-[0.75rem] text-destructive">{errors[`ptSlabs.${i}.${k}`]}</p>}
                    </div>
                  ))}
                  {edit && s.ptSlabs.length > 1 ? (
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-sm"
                      aria-label={`Remove slab ${i + 1}`}
                      onClick={() => setS((x) => ({ ...x, ptSlabs: x.ptSlabs.filter((_, j) => j !== i) }))}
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
              onClick={() =>
                setS((x) => {
                  const slabs = [...x.ptSlabs];
                  slabs.splice(Math.max(slabs.length - 1, 0), 0, { upTo: "", amount: "0", february: "0" });
                  return { ...x, ptSlabs: slabs };
                })
              }
            >
              <Plus />
              Add slab
            </Button>
          )}
          <p className="text-[0.8125rem] text-muted-foreground">To stop charging PT, keep one slab with tax 0.</p>
        </CardBody>
      </Card>
      <Card className="p-4 text-[0.8125rem] text-muted-foreground">
        TDS on salary is not worked out here: enter each employee&apos;s monthly TDS on their record, from their tax declaration. Payroll deducts it, up to what
        the month&apos;s pay leaves.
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
