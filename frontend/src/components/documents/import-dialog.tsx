"use client";

import { useRef, useState, type ReactNode } from "react";
import { useMutation } from "@tanstack/react-query";
import { Download, FileUp, Upload } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { downloadFile, formatAmount, formatFixed, parseFixed, useModuleCall, type DocumentModule } from "@/lib/documents";
import { makeRequestIdentity, REQUEST_IDENTITY_ERROR } from "@/lib/request-identity";
import { Button } from "@/components/ui/button";
import { FormDialog, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { importContentHash, importIntentSlot, releaseImportKey, takeImportKey } from "./import-intent";

const MAX_BYTES = 900 * 1024;

export type ImportRow = { row: number; total?: string; id?: string };

export type ImportResultOf<T extends ImportRow> = {
  ok: boolean;
  committed: boolean;
  errors: { row: number; column?: string; message: string }[];
} & Record<string, T[] | boolean | { row: number; column?: string; message: string }[]>;

export type ImportColumn<T> = { title: string; right?: boolean; cell: (r: T) => ReactNode };

export type ImportSpec<T extends ImportRow> = {
  module: DocumentModule;
  /** Path under the module, like "invoices/import"; the template is at path + "/template". */
  path: string;
  /** Field of the answer that lists the documents, like "invoices". */
  listKey: string;
  title: string;
  description: string;
  hint: string;
  /** Singular and plural of the document, like ["invoice", "invoices"]. */
  noun: [string, string];
  /** What the success note says will happen on import; drafts by default. */
  savedAs?: string;
  /** The success message; "N invoices imported as drafts." by default. */
  done?: (n: number) => string;
  columns: ImportColumn<T>[];
};

/** Imports documents from a CSV file as drafts: check the file first, then save every document or none. */
export function ImportButton<T extends ImportRow>({ spec }: { spec: ImportSpec<T> }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>
        <Upload />
        Import
      </Button>
      {open && <ImportDialog spec={spec} onClose={() => setOpen(false)} />}
    </>
  );
}

function ImportDialog<T extends ImportRow>({ spec, onClose }: { spec: ImportSpec<T>; onClose: () => void }) {
  const { companyId, branchId, me } = useCompany();
  const { call, refresh } = useModuleCall(spec.module);
  const [file, setFile] = useState<{ name: string; text: string } | null>(null);
  const [fileError, setFileError] = useState("");
  const [result, setResult] = useState<{ ok: boolean; committed: boolean; errors: ImportResultOf<T>["errors"]; docs: T[] } | null>(null);
  // The screen makes the key. A sales invoice or purchase bill commit is refused without it.
  const commitKey = useRef("");
  const intentSlot = useRef("");
  const intentKey = async (csv: string) => {
    const hash = await importContentHash(csv);
    const slot = importIntentSlot(
      { actorId: me.user.id, companyId, module: spec.module, path: spec.path },
      hash,
    );
    intentSlot.current = slot;
    return takeImportKey(slot);
  };
  const word = (n: number) => `${n} ${n === 1 ? spec.noun[0] : spec.noun[1]}`;

  const template = useMutation({
    mutationFn: () => downloadFile(`/c/${companyId}/${spec.module}/${spec.path}/template`, branchId),
    onError: (e) => toast.error(errorMessage(e)),
  });
  const run = useMutation({
    mutationFn: async (commit: boolean) => {
      const r = await call<ImportResultOf<T>>(
        spec.path,
        "POST",
        { csv: file?.text ?? "", commit },
        commit ? { "Idempotency-Key": (commitKey.current = await intentKey(file?.text ?? "")) } : undefined,
      );
      return { ok: r.ok, committed: r.committed, errors: r.errors, docs: (r[spec.listKey] as T[] | undefined) ?? [] };
    },
    onSuccess: (r) => {
      setResult(r);
      if (r.ok && r.committed) {
        if (intentSlot.current) releaseImportKey(intentSlot.current);
        toast.success(spec.done ? spec.done(r.docs.length) : `${word(r.docs.length)} imported as drafts.`);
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
    try {
      commitKey.current = makeRequestIdentity();
    } catch {
      setFileError(REQUEST_IDENTITY_ERROR);
      return;
    }
    setFile({ name: f.name, text: await f.text() });
  };

  const checked = result && !result.committed;
  const total = (result?.docs ?? []).reduce((s, i) => s + (parseFixed(i.total ?? "0", 2) ?? BigInt(0)), BigInt(0));
  const hasTotal = (result?.docs ?? []).some((d) => d.total !== undefined);

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={spec.title}
      className="max-w-3xl"
      description={spec.description}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          {checked && result.ok ? (
            <Button loading={run.isPending} onClick={() => run.mutate(true)}>
              <Upload />
              Import {word(result.docs.length)}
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
          <span className="text-muted-foreground">{spec.hint}</span>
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
          <Alert tone="success" title={`The file is correct: ${word(result.docs.length)}${hasTotal ? `, ₹${formatAmount(formatFixed(total, 2))} in all` : ""}`}>
            {spec.savedAs ?? "Nothing is saved yet. Import them to save them as drafts."}
          </Alert>
        )}
        {result && result.docs.length > 0 && (
          <div className="max-h-64 overflow-y-auto rounded-md border">
            <Table>
              <THead>
                <TR>
                  {spec.columns.map((c) => (
                    <TH key={c.title} className={c.right ? "text-right" : undefined}>
                      {c.title}
                    </TH>
                  ))}
                </TR>
              </THead>
              <tbody>
                {result.docs.map((d) => (
                  <TR key={d.row}>
                    {spec.columns.map((c) => (
                      <TD key={c.title} className={c.right ? "text-right" : undefined}>
                        {c.cell(d)}
                      </TD>
                    ))}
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
