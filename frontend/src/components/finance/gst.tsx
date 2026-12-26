"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Download, FileJson } from "lucide-react";
import { toast } from "sonner";
import { api, errorMessage } from "@/lib/api";
import {
  amountOrBlank,
  downloadFile,
  formatAmount,
  useGST,
  type GSTAmounts,
  type GSTInvoice,
  type GSTNote,
  type GSTR3BRow,
  type GSTResponse,
} from "@/lib/finance";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { FormDialog, Select } from "@/components/ui/controls";
import { Alert, Card, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import {
  fieldErrors,
  formatDate,
  Loaded,
  ReportsPage,
  Segmented,
} from "./shared";

type Return = "gstr1" | "gstr3b";
const lastMonth = () => {
  const [y, m] = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" })
    .format(new Date())
    .split("-")
    .map(Number);
  const d = new Date(Date.UTC(y, m - 2, 1));
  return `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, "0")}`;
};
const monthLabel = (m: string) =>
  new Date(`${m}-01T00:00:00`).toLocaleDateString("en-IN", {
    month: "long",
    year: "numeric",
  });

/** GSTR-1 and GSTR-3B of a month for one state of registration, to check and key in on the GST portal. */
export function GSTView() {
  const { companyId } = useCompany();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const ret = (get("return") === "gstr3b" ? "gstr3b" : "gstr1") as Return;
  const setParams = (next: Record<string, string>) => {
    const p = new URLSearchParams(params);
    for (const [k, v] of Object.entries(next)) {
      if (v) p.set(k, v);
      else p.delete(k);
    }
    router.replace(`${pathname}${p.size ? `?${p}` : ""}`, { scroll: false });
  };
  const query = new URLSearchParams({ month: get("month") || lastMonth() });
  if (get("gstin")) query.set("gstin", get("gstin"));
  else if (get("state")) query.set("state", get("state"));
  const res = useGST(query.toString());
  const exportCsv = useMutation({
    mutationFn: () =>
      downloadFile(
        `/c/${companyId}/reports/gst/export?${query}&return=${ret}`,
        null,
      ),
    onError: (e) => toast.error(errorMessage(e)),
  });
  const exportJson = useMutation({
    mutationFn: () =>
      downloadFile(
        `/c/${companyId}/reports/gst/export?${query}&return=gstr1&format=json`,
        null,
      ),
    onError: (e) => toast.error(errorMessage(e)),
  });

  return (
    <ReportsPage
      resource="reports.gst"
      title="GST returns"
      description="Worked out from the approved sales invoices and purchase bills of every branch registered in the state, ready to check and key in on the GST portal."
      crumbs={[{ label: "GST returns" }]}
      actions={
        res.data?.can.download && (
          <>
            {ret === "gstr1" && (
              <Button
                variant="outline"
                loading={exportJson.isPending}
                disabled={!res.data.gstin || res.data.final === false}
                title={
                  !res.data.gstin
                    ? "Set the state's GSTIN on a branch first"
                    : res.data.final === false
                      ? "Held until every listed document has one registration"
                      : "The file the GST portal's GSTR-1 offline upload takes"
                }
                onClick={() => exportJson.mutate()}
              >
                <FileJson />
                JSON for portal
              </Button>
            )}
            <Button
              variant="outline"
              loading={exportCsv.isPending}
              disabled={res.data.final === false}
              title={
                res.data.final === false
                  ? "Held until every listed document has one registration"
                  : undefined
              }
              onClick={() => exportCsv.mutate()}
            >
              <Download />
              Export {ret === "gstr1" ? "GSTR-1" : "GSTR-3B"}
            </Button>
          </>
        )
      }
    >
      <Card className="mb-4 flex flex-wrap items-end gap-3 p-4">
        <Field label="Month" htmlFor="gst-month">
          <Input
            id="gst-month"
            type="month"
            className="w-44"
            value={get("month") || lastMonth()}
            max={res.data?.today.slice(0, 7)}
            onChange={(e) => setParams({ month: e.target.value })}
          />
        </Field>
        {res.data && res.data.states.length > 1 && (
          <Field label="GST registration" htmlFor="gst-state">
            <Select
              id="gst-state"
              className="w-72"
              value={`${res.data.state}|${res.data.gstin}`}
              onChange={(e) => {
                const [state, gstin] = e.target.value.split("|");
                setParams(gstin ? { gstin, state: "" } : { state, gstin: "" });
              }}
            >
              {res.data.states.map((s) => (
                <option
                  key={`${s.code}|${s.gstin}`}
                  value={`${s.code}|${s.gstin}`}
                >
                  {s.gstin || "No GSTIN"} · {s.code} {s.name}
                  {s.historical ? " (old registration)" : ""}
                </option>
              ))}
            </Select>
          </Field>
        )}
        <Segmented<Return>
          label="Return"
          value={ret}
          onChange={(v) => setParams({ return: v === "gstr1" ? "" : v })}
          options={[
            { value: "gstr1", label: "GSTR-1" },
            { value: "gstr3b", label: "GSTR-3B" },
          ]}
        />
      </Card>
      <Loaded query={res} rows={8}>
        {(d) => (
          <div
            className={cn(
              "space-y-6",
              res.isPlaceholderData && "opacity-60 transition-opacity",
            )}
          >
            <Heading data={d} ret={ret} />
            <Holds data={d} />
            {ret === "gstr1" ? <GSTR1 data={d} /> : <GSTR3B data={d} />}
          </div>
        )}
      </Loaded>
    </ReportsPage>
  );
}

function Heading({ data: d, ret }: { data: GSTResponse; ret: Return }) {
  const due = ret === "gstr1" ? d.due.gstr1 : d.due.gstr3b;
  return (
    <div className="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h2 className="text-lg font-semibold">
          {ret === "gstr1" ? "GSTR-1" : "GSTR-3B"} for {monthLabel(d.month)}
        </h2>
        <p className="text-[0.8125rem] text-muted-foreground">
          {d.gstin ? (
            <span className="font-medium text-foreground">GSTIN {d.gstin}</span>
          ) : (
            <span className="text-warning">
              No GSTIN on record for this state
            </span>
          )}{" "}
          · {d.states.find((s) => s.code === d.state)?.name} ·{" "}
          {d.branches.join(", ") || "no branch uses it today"}
        </p>
      </div>
      <p
        className={cn(
          "text-[0.8125rem]",
          due < d.today ? "text-muted-foreground" : "font-medium",
        )}
      >
        {due < d.today ? "Was due" : "Due"} by {formatDate(due)} for a monthly
        filer
      </p>
    </div>
  );
}

const money = (v: string) => (
  <span
    className={cn("tabular-nums", !/[1-9]/.test(v) && "text-muted-foreground")}
  >
    {formatAmount(v)}
  </span>
);

function Section({
  title,
  description,
  count,
  children,
}: {
  title: string;
  description?: string;
  count?: number;
  children: React.ReactNode;
}) {
  return (
    <Card className="overflow-hidden">
      <CardHeader
        title={count === undefined ? title : `${title} (${count})`}
        description={description}
      />
      <div className="overflow-x-auto">{children}</div>
    </Card>
  );
}

const th = "px-3 py-2 font-medium whitespace-nowrap";
const td = "px-3 py-2 whitespace-nowrap";

function Head({ cols, right = [] }: { cols: string[]; right?: number[] }) {
  return (
    <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
      <tr>
        {cols.map((c, i) => (
          <th
            key={c}
            className={cn(
              th,
              right.includes(i) && "text-right",
              i === 0 && "pl-5",
            )}
          >
            {c}
          </th>
        ))}
      </tr>
    </thead>
  );
}

function Empty({
  cols,
  text = "None this month.",
}: {
  cols: number;
  text?: string;
}) {
  return (
    <tr>
      <td
        colSpan={cols}
        className="px-5 py-4 text-[0.8125rem] text-muted-foreground"
      >
        {text}
      </td>
    </tr>
  );
}

const TAX_COLS = ["Taxable value", "Integrated", "Central", "State/UT", "Cess"];
function TaxCells({
  a,
  skipTaxable,
}: {
  a: GSTAmounts;
  skipTaxable?: boolean;
}) {
  return (
    <>
      {!skipTaxable && (
        <td className={cn(td, "text-right")}>{money(a.taxable)}</td>
      )}
      <td className={cn(td, "text-right")}>{money(a.igst)}</td>
      <td className={cn(td, "text-right")}>{money(a.cgst)}</td>
      <td className={cn(td, "text-right")}>{money(a.sgst)}</td>
      <td className={cn(td, "text-right")}>{money(a.cess)}</td>
    </>
  );
}

function InvoiceTable({
  invoices,
  party,
  exports,
}: {
  invoices: GSTInvoice[];
  party?: boolean;
  exports?: boolean;
}) {
  const cols = [
    ...(party ? ["Recipient"] : []),
    ...(exports ? ["Type"] : []),
    "Invoice",
    "Value",
    "Place of supply",
    "Rate %",
    ...TAX_COLS,
  ];
  const first = (party ? 1 : 0) + (exports ? 1 : 0);
  return (
    <table className="w-full min-w-[56rem] text-sm">
      <Head
        cols={cols}
        right={[
          first + 1,
          first + 3,
          first + 4,
          first + 5,
          first + 6,
          first + 7,
          first + 8,
        ]}
      />
      <tbody>
        {invoices.length === 0 && <Empty cols={cols.length} />}
        {invoices.flatMap((inv) =>
          inv.rows.map((r, i) => (
            <tr
              key={`${inv.number}-${r.rate}`}
              className={cn(i === 0 && "border-t")}
            >
              {party && (
                <td className={cn(td, "pl-5")}>
                  {i === 0 && (
                    <>
                      <span className="font-medium">{inv.name}</span>
                      <span className="block font-mono text-[0.75rem] text-muted-foreground">
                        {inv.gstin}
                      </span>
                    </>
                  )}
                </td>
              )}
              {exports && (
                <td className={cn(td, !party && "pl-5")}>
                  {i === 0 &&
                    (inv.type === "WPAY"
                      ? "With tax paid"
                      : "Under bond or LUT")}
                </td>
              )}
              <td className={cn(td, first === 0 && "pl-5")}>
                {i === 0 && (
                  <>
                    <span className="font-medium">{inv.number}</span>
                    <span className="block text-[0.75rem] text-muted-foreground">
                      {formatDate(inv.date)}
                    </span>
                  </>
                )}
              </td>
              <td className={cn(td, "text-right")}>
                {i === 0 && money(inv.value)}
              </td>
              <td className={td}>{i === 0 && `${inv.pos} ${inv.posName}`}</td>
              <td className={cn(td, "text-right tabular-nums")}>{r.rate}</td>
              <TaxCells a={r} />
            </tr>
          )),
        )}
      </tbody>
    </table>
  );
}

function NoteTable({ notes, party }: { notes: GSTNote[]; party?: boolean }) {
  const cols = [
    ...(party ? ["Recipient"] : ["Type"]),
    "Note",
    "Against invoice",
    "Note value",
    "Place of supply",
    "Rate %",
    ...TAX_COLS,
  ];
  return (
    <table className="w-full min-w-[60rem] text-sm">
      <Head cols={cols} right={[3, 5, 6, 7, 8, 9, 10]} />
      <tbody>
        {notes.length === 0 && <Empty cols={cols.length} />}
        {notes.flatMap((n) =>
          n.rows.map((r, i) => (
            <tr
              key={`${n.number}-${r.rate}`}
              className={cn(i === 0 && "border-t")}
            >
              <td className={cn(td, "pl-5")}>
                {i === 0 &&
                  (party ? (
                    <>
                      <span className="font-medium">{n.name}</span>
                      <span className="block font-mono text-[0.75rem] text-muted-foreground">
                        {n.gstin}
                      </span>
                    </>
                  ) : (
                    n.urType
                  ))}
              </td>
              <td className={td}>
                {i === 0 && (
                  <>
                    <span className="font-medium">{n.number}</span>
                    <span className="block text-[0.75rem] text-muted-foreground">
                      {formatDate(n.date)}
                    </span>
                  </>
                )}
              </td>
              <td className={td}>
                {i === 0 && (
                  <>
                    <span>{n.origNumber}</span>
                    <span className="block text-[0.75rem] text-muted-foreground">
                      {formatDate(n.origDate)}
                    </span>
                  </>
                )}
              </td>
              <td className={cn(td, "text-right")}>
                {i === 0 && money(n.value)}
              </td>
              <td className={td}>{i === 0 && `${n.pos} ${n.posName}`}</td>
              <td className={cn(td, "text-right tabular-nums")}>{r.rate}</td>
              <TaxCells a={r} />
            </tr>
          )),
        )}
      </tbody>
    </table>
  );
}

function GSTR1({ data: d }: { data: GSTResponse }) {
  const r = d.gstr1;
  const s = r.summary;
  const sections: { key: keyof typeof s; label: string }[] = [
    { key: "b2b", label: "4A B2B" },
    { key: "b2cl", label: "5 B2C large" },
    { key: "exports", label: "6A Exports" },
    { key: "b2cs", label: "7 B2C small" },
    { key: "nil", label: "8 Nil rated" },
    { key: "cdnr", label: "9B Credit notes, registered" },
    { key: "cdnur", label: "9B Credit notes, unregistered" },
  ];
  return (
    <>
      <Section
        title="Summary"
        description="Approved sales invoices and credit notes dated in the month, by the table of GSTR-1 they belong to. Credit notes to other unregistered buyers are taken off table 7."
      >
        <table className="w-full min-w-[44rem] text-sm">
          <Head
            cols={["Table", "Documents", ...TAX_COLS]}
            right={[1, 2, 3, 4, 5, 6]}
          />
          <tbody>
            {sections.map((x) => (
              <tr key={x.key} className="border-t">
                <td className={cn(td, "pl-5 font-medium")}>{x.label}</td>
                <td className={cn(td, "text-right tabular-nums")}>
                  {s[x.key].count}
                </td>
                <TaxCells a={s[x.key]} />
              </tr>
            ))}
          </tbody>
        </table>
      </Section>
      <Section
        title="4A B2B invoices"
        description="Supplies to registered persons, by invoice and rate. Nil-rated lines are in table 8."
        count={r.b2b.length}
      >
        <InvoiceTable invoices={r.b2b} party />
      </Section>
      <Section
        title="5 B2C large invoices"
        description="Inter-state supplies to unregistered persons where the invoice is worth more than ₹1,00,000."
        count={r.b2cl.length}
      >
        <InvoiceTable invoices={r.b2cl} />
      </Section>
      <Section
        title="6A Exports"
        description="Invoices with place of supply 96. Add the port code and shipping bill on the portal."
        count={r.exports.length}
      >
        <InvoiceTable invoices={r.exports} exports />
      </Section>
      <Section
        title="7 B2C small"
        description="Every other supply to unregistered persons, by place of supply and rate."
      >
        <table className="w-full min-w-[44rem] text-sm">
          <Head
            cols={["Place of supply", "Supply", "Rate %", ...TAX_COLS]}
            right={[2, 3, 4, 5, 6, 7]}
          />
          <tbody>
            {r.b2cs.length === 0 && <Empty cols={8} />}
            {r.b2cs.map((x) => (
              <tr key={`${x.pos}-${x.rate}`} className="border-t">
                <td className={cn(td, "pl-5")}>
                  {x.pos} {x.posName}
                </td>
                <td className={td}>
                  {x.inter ? "Inter-state" : "Intra-state"}
                </td>
                <td className={cn(td, "text-right tabular-nums")}>{x.rate}</td>
                <TaxCells a={x} />
              </tr>
            ))}
          </tbody>
        </table>
      </Section>
      <Section title="8 Nil rated, exempted and non-GST supplies">
        <table className="w-full min-w-[36rem] text-sm">
          <Head
            cols={["Description", "Nil rated", "Exempted", "Non-GST"]}
            right={[1, 2, 3]}
          />
          <tbody>
            {r.nil.map((x) => (
              <tr key={x.description} className="border-t">
                <td className={cn(td, "pl-5")}>{x.description}</td>
                <td className={cn(td, "text-right")}>{money(x.nilRated)}</td>
                <td className={cn(td, "text-right")}>{money(x.exempted)}</td>
                <td className={cn(td, "text-right")}>{money(x.nonGst)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </Section>
      <Section
        title="9B Credit notes, registered (CDNR)"
        description="Credit notes to registered buyers, with the invoice each reduces. Amounts are what the note takes off."
        count={r.cdnr.length}
      >
        <NoteTable notes={r.cdnr} party />
      </Section>
      <Section
        title="9B Credit notes, unregistered (CDNUR)"
        description="Credit notes to unregistered buyers on B2C large invoices and on exports."
        count={r.cdnur.length}
      >
        <NoteTable notes={r.cdnur} />
      </Section>
      {(["b2b", "b2c"] as const).map((k) => (
        <Section
          key={k}
          title={`12 HSN summary, ${k.toUpperCase()}`}
          description={
            k === "b2b"
              ? "Supplies to registered persons."
              : "Supplies to unregistered persons and exports."
          }
        >
          <table className="w-full min-w-[52rem] text-sm">
            <Head
              cols={[
                "HSN or SAC",
                "Unit",
                "Quantity",
                "Total value",
                "Rate %",
                ...TAX_COLS,
              ]}
              right={[2, 3, 4, 5, 6, 7, 8, 9]}
            />
            <tbody>
              {r.hsn[k].length === 0 && <Empty cols={10} />}
              {r.hsn[k].map((x) => (
                <tr key={`${x.hsn}-${x.unit}-${x.rate}`} className="border-t">
                  <td className={cn(td, "pl-5 font-mono")}>{x.hsn}</td>
                  <td className={td}>{x.unit}</td>
                  <td className={cn(td, "text-right tabular-nums")}>
                    {x.quantity}
                  </td>
                  <td className={cn(td, "text-right")}>{money(x.value)}</td>
                  <td className={cn(td, "text-right tabular-nums")}>
                    {x.rate}
                  </td>
                  <TaxCells a={x} />
                </tr>
              ))}
            </tbody>
          </table>
        </Section>
      ))}
      <Section
        title="13 Documents issued"
        description="Invoice and credit note numbers used in the month, cancelled ones included."
      >
        <table className="w-full min-w-[40rem] text-sm">
          <Head
            cols={["Series", "From", "To", "Total", "Cancelled", "Net issued"]}
            right={[3, 4, 5]}
          />
          <tbody>
            {r.docs.length === 0 && <Empty cols={6} />}
            {r.docs.map((x) => (
              <tr key={`${x.nature}-${x.series}`} className="border-t">
                <td className={cn(td, "pl-5 font-medium")}>
                  {x.series}
                  <span className="block text-[0.75rem] font-normal text-muted-foreground">
                    {x.nature}
                  </span>
                </td>
                <td className={td}>{x.from}</td>
                <td className={td}>{x.to}</td>
                <td className={cn(td, "text-right tabular-nums")}>{x.total}</td>
                <td className={cn(td, "text-right tabular-nums")}>
                  {x.cancelled}
                </td>
                <td className={cn(td, "text-right tabular-nums")}>{x.net}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </Section>
      <Notes />
    </>
  );
}

function RowsTable({
  rows,
  taxable = true,
  total,
}: {
  rows: GSTR3BRow[];
  taxable?: boolean;
  total?: { label: string; a: GSTAmounts };
}) {
  const cols = taxable
    ? ["Nature of supplies", ...TAX_COLS]
    : ["Details", ...TAX_COLS.slice(1)];
  return (
    <table className="w-full min-w-[48rem] text-sm">
      <Head cols={cols} right={cols.map((_, i) => i).slice(1)} />
      <tbody>
        {rows.map((x) => (
          <tr key={x.key} className="border-t">
            <td className={cn(td, "pl-5 whitespace-normal")}>
              <span className="mr-2 font-medium tabular-nums">{x.key}</span>
              {x.label}
            </td>
            <TaxCells a={x} skipTaxable={!taxable} />
          </tr>
        ))}
        {total && (
          <tr className="border-t-2 font-semibold">
            <td className={cn(td, "pl-5")}>{total.label}</td>
            <TaxCells a={total.a} skipTaxable={!taxable} />
          </tr>
        )}
      </tbody>
    </table>
  );
}

function GSTR3B({ data: d }: { data: GSTResponse }) {
  const r = d.gstr3b;
  return (
    <>
      <Section title="3.1 Outward supplies and inward supplies liable to reverse charge">
        <RowsTable rows={r.outward} />
      </Section>
      <Section
        title="3.2 Inter-state supplies to unregistered persons"
        description="Already in 3.1(a), shown here by place of supply."
      >
        <table className="w-full min-w-[32rem] text-sm">
          <Head
            cols={["Place of supply", "Taxable value", "Integrated tax"]}
            right={[1, 2]}
          />
          <tbody>
            {r.interStateUnregistered.length === 0 && <Empty cols={3} />}
            {r.interStateUnregistered.map((x) => (
              <tr key={x.pos} className="border-t">
                <td className={cn(td, "pl-5")}>
                  {x.pos} {x.posName}
                </td>
                <td className={cn(td, "text-right")}>{money(x.taxable)}</td>
                <td className={cn(td, "text-right")}>{money(x.igst)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </Section>
      <Section
        title="4 Eligible input tax credit"
        description="From the approved purchase bills booked in the month. Check it against GSTR-2B before filing: credit the supplier has not reported cannot be claimed."
      >
        <RowsTable
          rows={[...r.itc, ...r.itcReversed]}
          taxable={false}
          total={{ label: "4(C) Net ITC available", a: r.netItc }}
        />
        <BroughtForward data={d} />
      </Section>
      <Section title="5 Exempt, nil rated and non-GST inward supplies">
        <table className="w-full min-w-[36rem] text-sm">
          <Head
            cols={["Nature of supplies", "Inter-state", "Intra-state"]}
            right={[1, 2]}
          />
          <tbody>
            {r.inwardExempt.map((x) => (
              <tr key={x.label} className="border-t">
                <td className={cn(td, "pl-5 whitespace-normal")}>{x.label}</td>
                <td className={cn(td, "text-right")}>{money(x.inter)}</td>
                <td className={cn(td, "text-right")}>{money(x.intra)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </Section>
      <Section
        title="6.1 Payment of tax"
        description="Integrated tax credit is used up first, against integrated tax and then central and state tax. Central and state tax credit are never used for each other. Reverse-charge tax is paid in cash."
      >
        <table className="w-full min-w-[56rem] text-sm">
          <Head
            cols={[
              "Head",
              "Tax payable",
              "By integrated ITC",
              "By central ITC",
              "By state ITC",
              "In cash",
              "Reverse charge in cash",
            ]}
            right={[1, 2, 3, 4, 5, 6]}
          />
          <tbody>
            {r.payment.map((x) => (
              <tr key={x.head} className="border-t">
                <td className={cn(td, "pl-5 font-medium")}>{x.head}</td>
                <td className={cn(td, "text-right")}>{money(x.payable)}</td>
                <td className={cn(td, "text-right")}>
                  {amountOrBlank(x.byIgst)}
                </td>
                <td className={cn(td, "text-right")}>
                  {amountOrBlank(x.byCgst)}
                </td>
                <td className={cn(td, "text-right")}>
                  {amountOrBlank(x.bySgst)}
                </td>
                <td className={cn(td, "text-right")}>{money(x.cash)}</td>
                <td className={cn(td, "text-right")}>{money(x.rcm)}</td>
              </tr>
            ))}
            <tr className="border-t-2 font-semibold">
              <td className={cn(td, "pl-5")} colSpan={6}>
                To pay in cash this month
              </td>
              <td className={cn(td, "text-right tabular-nums")}>
                ₹{formatAmount(r.cashTotal)}
              </td>
            </tr>
          </tbody>
        </table>
        <p className="border-t px-5 py-3 text-[0.8125rem] text-muted-foreground">
          Credit left to carry forward: integrated ₹
          {formatAmount(r.creditLeft.igst)}, central ₹
          {formatAmount(r.creditLeft.cgst)}, state ₹
          {formatAmount(r.creditLeft.sgst)}.
        </p>
      </Section>
      <Notes />
    </>
  );
}

function Notes() {
  return (
    <Alert title="Before filing">
      <ul className="list-disc space-y-1 pl-5">
        <li>
          Only approved documents count, by their date: invoices by invoice
          date, bills by the date they were booked.
        </li>
        <li>
          Approved credit notes are in table 9B or netted off table 7, and debit
          notes reduce input tax credit in GSTR-3B. Amendments are not issued
          here yet, so those tables are empty.
        </li>
        <li>
          Credit brought forward is the opening credit set for the state,
          carried through each month since as worked out here. If a return was
          filed differently, set the opening credit again from the portal&apos;s
          electronic credit ledger. Interest and late fees are worked out by the
          portal.
        </li>
      </ul>
    </Alert>
  );
}

/** Credit brought forward from earlier months, with the state's opening credit and a way to set it. */
function BroughtForward({ data: d }: { data: GSTResponse }) {
  const { companyId } = useCompany();
  const qc = useQueryClient();
  const bf = d.gstr3b.broughtForward;
  const o = d.openingCredit;
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState({ month: "", igst: "", cgst: "", sgst: "" });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const save = useMutation({
    mutationFn: (body: typeof form) =>
      api(`/c/${companyId}/reports/gst/opening-credit`, {
        method: "PUT",
        body: { state: d.state, ...body },
      }),
    onSuccess: () => {
      setOpen(false);
      toast.success("Opening credit saved");
      void qc.invalidateQueries({ queryKey: ["reports", companyId] });
    },
    onError: (e) => {
      setErrors(fieldErrors(e));
      toast.error(errorMessage(e));
    },
  });
  const start = () => {
    setForm(
      o
        ? { month: o.month, igst: o.igst, cgst: o.cgst, sgst: o.sgst }
        : { month: d.month, igst: "", cgst: "", sgst: "" },
    );
    setErrors({});
    setOpen(true);
  };
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 border-t px-5 py-3 text-[0.8125rem]">
      <p className="text-muted-foreground">
        Credit brought forward from earlier months: integrated ₹
        {formatAmount(bf.igst)}, central ₹{formatAmount(bf.cgst)}, state ₹
        {formatAmount(bf.sgst)}.
        {o
          ? ` Opening credit set from ${monthLabel(o.month)} by ${o.updatedBy}.`
          : " No opening credit is set for this state."}
      </p>
      {d.can.editOpening && (
        <Button variant="outline" size="sm" onClick={start}>
          {o ? "Change opening credit" : "Set opening credit"}
        </Button>
      )}
      <FormDialog
        open={open}
        onOpenChange={setOpen}
        title="Opening input tax credit"
        description="The balance of the electronic credit ledger on the GST portal at the start of the month the returns start here. Later months bring forward what each month leaves unused. Set all three to 0 to clear it."
        footer={
          <>
            <Button variant="ghost" onClick={() => setOpen(false)}>
              Cancel
            </Button>
            <Button loading={save.isPending} onClick={() => save.mutate(form)}>
              Save
            </Button>
          </>
        }
      >
        <div className="grid gap-4 sm:grid-cols-2">
          <Field
            label="From the start of"
            htmlFor="oc-month"
            error={errors.month}
          >
            <Input
              id="oc-month"
              type="month"
              value={form.month}
              onChange={(e) => setForm({ ...form, month: e.target.value })}
            />
          </Field>
          <Field label="Integrated tax" htmlFor="oc-igst" error={errors.igst}>
            <Input
              id="oc-igst"
              inputMode="decimal"
              value={form.igst}
              onChange={(e) => setForm({ ...form, igst: e.target.value })}
            />
          </Field>
          <Field label="Central tax" htmlFor="oc-cgst" error={errors.cgst}>
            <Input
              id="oc-cgst"
              inputMode="decimal"
              value={form.cgst}
              onChange={(e) => setForm({ ...form, cgst: e.target.value })}
            />
          </Field>
          <Field label="State/UT tax" htmlFor="oc-sgst" error={errors.sgst}>
            <Input
              id="oc-sgst"
              inputMode="decimal"
              value={form.sgst}
              onChange={(e) => setForm({ ...form, sgst: e.target.value })}
            />
          </Field>
        </div>
      </FormDialog>
    </div>
  );
}

/** DUET-FIX 07: documents of the month whose registration is not known. Counted in no return; they hold the final CSV and JSON. */
export function Holds({ data: d }: { data: GSTResponse }) {
  const list = d.exceptions ?? [];
  if (list.length === 0) return null;
  return (
    <Alert
      tone="error"
      title={`${list.length} item(s) hold the final return for ${d.gstin || "this state"}`}
    >
      <p>
        These are not counted in any registration&apos;s return. Each needs
        evidence and a separate approval to give it one registration; nothing is
        moved by itself.
      </p>
      <ul
        className="mt-2 space-y-1 text-[0.8125rem]"
        aria-label="Items that hold the final return"
      >
        {list.map((e, i) => (
          <li key={`${e.kind}-${e.number}-${i}`}>
            <span className="font-medium">
              {e.kind} {e.number}
            </span>{" "}
            {e.date && formatDate(e.date)} {e.branch && `· ${e.branch}`}:{" "}
            {e.reason}
          </li>
        ))}
      </ul>
    </Alert>
  );
}
