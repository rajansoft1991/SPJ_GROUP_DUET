"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Download, FileUp, Upload } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { downloadFile, rupees, useFinanceCall, type StatementImportResult } from "@/lib/finance";
import { Button } from "@/components/ui/button";
import { FormDialog, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { formatDate } from "./shared";

const MAX_BYTES = 900 * 1024;

/** Reads a bank statement saved as CSV, matches it with the account's uncleared lines and clears the matches. */
export function StatementImportButton({ account }: { account: { id: string; code: string; name: string } }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>
        <Upload />
        Match a statement
      </Button>
      {open && <StatementImportDialog account={account} onClose={() => setOpen(false)} />}
    </>
  );
}

function StatementImportDialog({ account, onClose }: { account: { id: string; code: string; name: string }; onClose: () => void }) {
  const { companyId } = useCompany();
  const { call, refresh } = useFinanceCall();
  const [file, setFile] = useState<{ name: string; text: string } | null>(null);
  const [fileError, setFileError] = useState("");
  const [result, setResult] = useState<StatementImportResult | null>(null);

  const template = useMutation({
    mutationFn: () => downloadFile(`/c/${companyId}/finance/bank/statement/template`, null),
    onError: (e) => toast.error(errorMessage(e)),
  });
  const run = useMutation({
    mutationFn: (commit: boolean) =>
      call<StatementImportResult>("bank/statement/import", "POST", { accountId: account.id, csv: file?.text ?? "", commit }),
    onSuccess: (r) => {
      setResult(r);
      if (r.ok && r.committed) {
        toast.success(`${r.matched} line${r.matched === 1 ? "" : "s"} marked cleared from the statement.`);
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
      setFileError("The file is larger than 900 KB. Split the statement by month.");
      return;
    }
    setFile({ name: f.name, text: await f.text() });
  };

  const checked = result && result.ok && !result.committed;
  const matched = result?.matched ?? 0;

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title="Match a bank statement"
      className="max-w-4xl"
      description={`A statement row clears an uncleared entry of ${account.code} ${account.name} only when the Reference column names one full cheque number or UTR, one entry carries that same full reference, and the amount, direction and date window also match. A slash suffix stays part of the reference. The description is not used as the reference. A missing, contradictory, repeated or unmatched reference stays uncleared for you to check and select on the bank screen.`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          {checked && matched > 0 ? (
            <Button loading={run.isPending} onClick={() => run.mutate(true)}>
              Clear {matched} matched line{matched === 1 ? "" : "s"}
            </Button>
          ) : (
            <Button disabled={!file} loading={run.isPending} onClick={() => run.mutate(false)}>
              Check the statement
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
          <span className="text-muted-foreground">Download the statement from your bank as CSV or Excel and copy its rows into these columns.</span>
        </div>
        <label className="flex cursor-pointer items-center gap-3 rounded-lg border border-dashed px-4 py-4 hover:bg-hover">
          <FileUp className="size-5 text-muted-foreground" />
          <span className="flex-1">{file ? file.name : "Choose a CSV file"}</span>
          <input type="file" accept=".csv,text/csv" className="sr-only" onChange={(e) => pick(e.target.files?.[0])} />
        </label>
        {fileError && <Alert tone="error">{fileError}</Alert>}

        {result && !result.ok && (
          <Alert tone="error" title={`${result.errors.length} problem${result.errors.length === 1 ? "" : "s"} in the file`}>
            Nothing was matched. Correct these rows and check the statement again.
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
        {checked && (
          <Alert
            tone={matched > 0 ? "success" : "info"}
            title={`${matched} of ${result.rows.length} statement row${result.rows.length === 1 ? "" : "s"} matched`}
          >
            {matched > 0
              ? "Nothing is cleared yet. Clearing marks each matched entry cleared on its statement date. Rows that matched nothing stay uncleared for you to check and select on the bank screen."
              : "No row matches one uncleared entry by its full cheque number or UTR. Check the reference, then select the entry on the bank screen if it is the right one."}
          </Alert>
        )}
        {checked && result.rows.length > 0 && (
          <div className="max-h-80 overflow-y-auto rounded-md border">
            <Table>
              <THead>
                <TR>
                  <TH className="w-24">Date</TH>
                  <TH>Statement</TH>
                  <TH className="text-right">Amount</TH>
                  <TH>Entry in the books</TH>
                </TR>
              </THead>
              <tbody>
                {result.rows.map((r) => (
                  <TR key={r.row}>
                    <TD className="whitespace-nowrap">{formatDate(r.date)}</TD>
                    <TD>
                      <div>{r.description}</div>
                      {r.reference && <div className="text-xs text-muted-foreground">{r.reference}</div>}
                    </TD>
                    <TD className="whitespace-nowrap text-right tabular-nums">
                      {r.deposit ? <span className="text-success">+{rupees(r.deposit)}</span> : <span>-{rupees(r.withdrawal)}</span>}
                    </TD>
                    <TD>
                      {r.match ? (
                        <div className="space-y-0.5">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="font-medium">{r.match.number || "Entry"}</span>
                            <span className="text-muted-foreground">{formatDate(r.match.date)}</span>
                            {r.match.byReference && <Badge tone="success">Cheque or UTR matches</Badge>}
                          </div>
                          <div className="text-xs text-muted-foreground">{[r.match.party, r.match.narration].filter(Boolean).join(" · ")}</div>
                        </div>
                      ) : (
                        <span className="text-muted-foreground">{r.reason}</span>
                      )}
                    </TD>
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
