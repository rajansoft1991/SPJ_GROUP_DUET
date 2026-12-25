"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { useFinance, useFinanceCall } from "@/lib/finance";
import type { YearsResponse } from "@/lib/fiscal-year";
import { Button } from "@/components/ui/button";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field } from "@/components/ui/form";
import { Select } from "@/components/ui/controls";
import { useCompany } from "@/components/shell/context";
import { FinancePage, formatDate, Loaded } from "./shared";
import Link from "next/link";

export function YearsView() {
  const res = useFinance<YearsResponse>("years");
  return (
    <FinancePage
      resource="finance.period"
      title="Financial years"
      description="Each company starts and closes its own financial years. Start any year from 2008. A voucher date must fall in the year selected on screen. A closed year stays locked."
    >
      <Loaded query={res} rows={4}>
        {(d) => <Years data={d} />}
      </Loaded>
    </FinancePage>
  );
}

function Years({ data: d }: { data: YearsResponse }) {
  const { href } = useCompany();
  const { call, refresh } = useFinanceCall();
  const [pick, setPick] = useState(d.canStart[0]?.fiscalYear ?? "");
  const start = useMutation({
    mutationFn: () => call("years/start", "POST", { fiscalYear: pick }),
    onSuccess: () => {
      toast.success("Financial year started.");
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e), { duration: 10000 }),
  });

  return (
    <div className="space-y-6">
      <Alert title={d.years.length ? `${d.years.length} started year${d.years.length === 1 ? "" : "s"}` : "No financial year is started"}>
        Start the year you want to enter, including an earlier year. Choose that year on screen before entering a voucher in it. A closed year stays locked until it is reopened. Years close in order after they have ended.
      </Alert>

      {d.can.start && d.canStart.length > 0 && (
        <Card>
          <CardHeader title="Start a financial year" description={`This company's year starts in month ${d.startMonth}.`} />
          <CardBody className="flex flex-wrap items-end gap-3">
            <Field label="Year" htmlFor="fy-start">
              <Select id="fy-start" value={pick} onChange={(e) => setPick(e.target.value)}>
                {d.canStart.map((y) => (
                  <option key={y.fiscalYear} value={y.fiscalYear}>
                    {y.label} ({formatDate(y.start)} to {formatDate(y.end)})
                  </option>
                ))}
              </Select>
            </Field>
            <Button onClick={() => start.mutate()} disabled={!pick || start.isPending}>
              Start year
            </Button>
          </CardBody>
        </Card>
      )}

      <Card>
        <CardHeader title="Started years" />
        <CardBody>
          {d.years.length === 0 ? (
            <p className="text-sm text-muted-foreground">Start the year you want to enter. Any year from 2008 can be started.</p>
          ) : (
            <ul className="divide-y text-sm">
              {d.years.map((y) => (
                <li key={y.fiscalYear} className="flex items-center justify-between py-2">
                  <span>
                    FY {y.label}
                    <span className="ml-2 text-muted-foreground">
                      {formatDate(y.start)} to {formatDate(y.end)}
                    </span>
                  </span>
                  <Badge tone={y.status === "closed" ? "neutral" : "success"}>{y.status === "closed" ? "Closed" : "Open"}</Badge>
                </li>
              ))}
            </ul>
          )}
        </CardBody>
      </Card>

      <p className="text-sm">
        Close or reopen a year on <Link className="underline" href={href("finance/closing")}>Year-end closing</Link>.
      </p>
    </div>
  );
}
