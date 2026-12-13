"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Download, FileUp, Upload } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { downloadFile, formatAmount, formatFixed, parseFixed, useSalesCall, type ImportResult } from "@/lib/sales";
import { Button } from "@/components/ui/button";
import { FormDialog, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { formatDate } from "./shared";

const MAX_BYTES = 900 * 1024;

/** Imports invoices from a CSV file as drafts: check the file first, then save every invoice or none. */
export function ImportButton() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>
        <Upload />
        Import
      </Button>
      {open && <ImportDialog onClose={() => setOpen(false)} />}
    </>
  );
}

function ImportDialog({ onClose }: { onClose: () => void }) {
  const { companyId, branchId } = useCompany();
  const { call, refresh } = useSalesCall();
  const [file, setFile] = useState<{ name: string; text: string } | null>(null);
  const [fileError, setFileError] = useState("");
  const [result, setResult] = useState<ImportResult | null>(null);

  const template = useMutation({
    mutationFn: () => downloadFile(`/c/${companyId}/sales/invoices/import/template`, branchId),
    onError: (e) => toast.error(errorMessage(e)),
  });
  const run = useMutation({
    mutationFn: (commit: boolean) => call<ImportResult>("invoices/import", "POST", { csv: file?.text ?? "", commit }),
    onSuccess: (r) => {
      setResult(r);
      if (r.ok && r.committed) {
        toast.success(`${r.invoices.length} draft invoice${r.invoices.length === 1 ? "" : "s"} imported.`);
        refresh();
        onClose();
      }
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  const pick = async (f: File | undefined) => {
    setResult(null);
    setFileError("");
    setFile(null);
    if (!f) return;
    if (f.size > MAX_BYTES) {
      setFileError("The file is larger than 900 KB. Split it into smaller files.");
      return;
    }
    setFile({ name: f.name, text: await f.text() });
  };

  const checked = result && !result.committed;
  const total = (result?.invoices ?? []).reduce((s, i) => s + (parseFixed(i.total, 2) ?? BigInt(0)), BigInt(0));

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title="Import sales invoices"
      className="max-w-3xl"
      description="One row per invoice line. Rows with the same invoice key make one invoice. Invoices are saved as drafts, to approve as usual."
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          {checked && result.ok ? (
            <Button loading={run.isPending} onClick={() => run.mutate(true)}>
              <Upload />
              Import {result.invoices.length} invoice{result.invoices.length === 1 ? "" : "s"}
            </Button>
          ) : (
            <Button disabled={!file} loading={run.isPending} onClick={() => run.mutate(false)}>
              Check the file
            </Button>
          )}
        </>
      }
    >
      <div className="space-y-4 text-sm">
        <div className="flex flex-wrap items-center gap-3">
          <Button variant="ghost" size="sm" loading={template.isPending} onClick={() => template.mutate()}>
            <Download />
            Download the template
          </Button>
          <span className="text-muted-foreground">
            Item code fills the description, HSN, unit, rate and GST from the item; a blank due date uses the customer&apos;s credit days.
          </span>
        </div>
        <label className="flex cursor-pointer items-center gap-3 rounded-lg border border-dashed px-4 py-4 hover:bg-hover">
          <FileUp className="size-5 text-muted-foreground" />
          <span className="flex-1">{file ? file.name : "Choose a CSV file"}</span>
          <input type="file" accept=".csv,text/csv" className="sr-only" onChange={(e) => pick(e.target.files?.[0])} />
        </label>
        {fileError && <Alert tone="error">{fileError}</Alert>}

        {result && !result.ok && (
          <Alert tone="error" title={`${result.errors.length} problem${result.errors.length === 1 ? "" : "s"} in the file`}>
            Nothing was saved. Correct these rows and check the file again.
          </Alert>
        )}
        {result && result.errors.length > 0 && (
          <div className="max-h-64 overflow-y-auto rounded-md border">
            <Table>
              <THead>
                <TR>
                  <TH className="w-16">Row</TH>
                  <TH className="w-40">Column</TH>
                  <TH>Problem</TH>
                </TR>
              </THead>
              <tbody>
                {result.errors.map((e, i) => (
                  <TR key={i}>
                    <TD>{e.row || "File"}</TD>
                    <TD>{e.column ?? ""}</TD>
                    <TD>{e.message}</TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          </div>
        )}
        {checked && result.ok && (
          <Alert tone="success" title={`The file is correct: ${result.invoices.length} invoices, ₹${formatAmount(formatFixed(total, 2))} in all`}>
            Nothing is saved yet. Import them to save them as drafts.
          </Alert>
        )}
        {result && result.invoices.length > 0 && (
          <div className="max-h-64 overflow-y-auto rounded-md border">
            <Table>
              <THead>
                <TR>
                  <TH>Key</TH>
                  <TH>Customer</TH>
                  <TH>Branch</TH>
                  <TH>Date</TH>
                  <TH className="text-right">Lines</TH>
                  <TH className="text-right">Total</TH>
                </TR>
              </THead>
              <tbody>
                {result.invoices.map((i) => (
                  <TR key={i.key}>
                    <TD>{i.key}</TD>
                    <TD>{i.customer}</TD>
                    <TD>{i.branch}</TD>
                    <TD>{formatDate(i.invoiceDate)}</TD>
                    <TD className="text-right">{i.lines}</TD>
                    <TD className="text-right">₹{formatAmount(i.total)}</TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          </div>
        )}
      </div>
    </FormDialog>
  );
}
