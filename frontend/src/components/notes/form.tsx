"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useMemo, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { FileSearch, RotateCw } from "lucide-react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import { can } from "@/lib/permissions";
import {
  amountInWords,
  computeLineOn,
  taxLabel,
  taxRateHeading,
  usesGST,
  withTaxHeading,
  computeTotals,
  formatAmount,
  formatFixed,
  NOTE_KINDS,
  noteHref,
  parseFixed,
  trimZeros,
  useNotes,
  useNotesCall,
  type DocOption,
  type LineAmounts,
  type Note,
  type NoteKind,
  type NoteKindKey,
  type NoteReason,
  type NoteSource,
} from "@/lib/notes";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Checkbox, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { useTrackedChanges } from "@/lib/unsaved";
import { useBranchGuard, useKeepOpen } from "@/lib/form-context";
import { formYearDates } from "@/lib/fiscal-year";
import { KeepOpen } from "@/components/documents/shared";
import { RequestIdentityAlert } from "@/components/documents/request-identity-alert";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";
import { PageHeader } from "@/components/shell/page-header";
import { addressText, fieldErrors, formatDate, formError, Loaded, Lookup, moduleLabel, NotePage } from "./shared";

/** New credit or debit note, or a draft to edit. A new one starts from ?document= or a pick of the document. */
export function NoteFormView({ kind: key, noteId }: { kind: NoteKindKey; noteId?: string }) {
  const k = NOTE_KINDS[key];
  const { perms, href } = useCompany();
  // The note keeps its source's branch, so nothing here follows the working branch: changing it in
  // the top bar never reloads, unmounts or replaces an open entry (docs/OPERATIONAL_VIEWS.md).
  const note = useNotes<Note>(k, noteId ?? "", { enabled: !!noteId, anyBranch: true });
  const canStart = useKeepOpen(noteId ? true : can(perms, k.resource, "CREATE"));
  const title = noteId ? `Edit draft ${k.noun}` : `New ${k.noun}`;

  return (
    <NotePage kind={k} title={title} bare entry>
      <PageHeader
        title={title}
        crumbs={[
          { label: moduleLabel(k) },
          { label: k.title, href: href(noteHref(k)) },
          ...(noteId ? [{ label: "Draft", href: href(noteHref(k, noteId)) }, { label: "Edit" }] : [{ label: "New" }]),
        ]}
      />
      {!canStart ? (
        <Alert tone="error" title={`You cannot create ${k.title.toLowerCase()} here`}>
          Your roles do not include creating {k.title.toLowerCase()} at any branch of this company.
        </Alert>
      ) : noteId ? (
        <Loaded query={note} rows={8}>
          {(n) => (
            <KeepOpen
              open={n.can.edit}
              closed={
                <Alert tone="error" title={`This ${k.noun} cannot be edited`}>
                  {n.status === "draft" ? `Your roles do not include editing ${k.title.toLowerCase()} at ${n.branch.name}.` : "Only drafts can be edited."}{" "}
                  <Link href={href(noteHref(k, n.id))} className="text-primary hover:underline">
                    Open it
                  </Link>
                </Alert>
              }
            >
              <SourceLoader k={k} docId={n.document.id} note={n} onReload={() => note.refetch()} />
            </KeepOpen>
          )}
        </Loaded>
      ) : (
        <NewNote k={k} />
      )}
    </NotePage>
  );
}

function NewNote({ k }: { k: NoteKind }) {
  const params = useSearchParams();
  const [docId, setDocId] = useState(params.get("document") ?? "");
  if (docId) return <SourceLoader key={docId} k={k} docId={docId} onChangeDoc={() => setDocId("")} />;
  return (
    <Card className="max-w-2xl">
      <CardHeader
        title={`Which ${k.doc.noun}?`}
        description={`A ${k.noun} is always made against one approved ${k.doc.noun}. Its ${k.party.toLowerCase()}, tax and lines come from there.`}
      />
      <CardBody>
        <Field label={k.doc.title} htmlFor="note-doc">
          <Lookup<DocOption>
            module={k.module}
            id="note-doc"
            autoFocus
            placeholder={`Search by ${k.doc.noun} number or ${k.party.toLowerCase()} name…`}
            path={(q) => `${k.path}/documents?q=${encodeURIComponent(q)}`}
            onPick={(d) => setDocId(d.id)}
            render={(d) => (
              <>
                <div className="font-medium">
                  {d.number} · {d.party}
                </div>
                <div className="text-[0.75rem] text-muted-foreground">
                  {formatDate(d.date)} · {d.branch} · ₹{formatAmount(d.total)}
                </div>
              </>
            )}
            empty={
              <span className="flex items-center gap-2">
                <FileSearch className="size-4" />
                No approved {k.doc.noun} matches.
              </span>
            }
          />
        </Field>
      </CardBody>
    </Card>
  );
}

function SourceLoader({ k, docId, note, onReload, onChangeDoc }: { k: NoteKind; docId: string; note?: Note; onReload?: () => void; onChangeDoc?: () => void }) {
  const source = useNotes<NoteSource>(k, `documents/${docId}${note ? `?note=${note.id}` : ""}`, { anyBranch: true });
  return (
    <>
      {source.isError && onChangeDoc && (
        <Button variant="outline" size="sm" className="mb-3" onClick={onChangeDoc}>
          Choose another {k.doc.noun}
        </Button>
      )}
      <Loaded query={source} rows={8}>
        {(s) => <NoteForm key={note?.version ?? docId} k={k} source={s} note={note} onReload={onReload} onChangeDoc={onChangeDoc} />}
      </Loaded>
    </>
  );
}

type LineDraft = { lineNo: number; on: boolean; quantity: string; rate: string };

const FORM_FIELDS = ["docId", "noteDate", "reason", "notes", "lines"];

function NoteForm({
  k,
  source,
  note,
  onReload,
  onChangeDoc,
}: {
  k: NoteKind;
  source: NoteSource;
  note?: Note;
  onReload?: () => void;
  onChangeDoc?: () => void;
}) {
  const { perms, href, company, companyId } = useCompany();
  const router = useRouter();
  const { call, refresh } = useNotesCall(k, { anyBranch: true });
  // The note's branch is its source document's (a draft keeps its own): rights are checked there.
  const branchId = note?.branch.id ?? source.branchId ?? "";
  const branchGuard = useBranchGuard(k.resource, branchId, !!note, [{ id: branchId, name: note?.branch.name ?? source.branch }]);
  const yearDates = formYearDates(companyId, source.today, company.fiscalYearStart);
  const [noteDate, setNoteDate] = useState(note?.noteDate ?? yearDates.max);
  const [reason, setReason] = useState<NoteReason>(note?.reason ?? "return");
  const [notes, setNotes] = useState(note?.notes ?? "");
  const [lines, setLines] = useState<LineDraft[]>(() =>
    source.lines.map((l) => {
      const mine = note?.lines.find((x) => x.docLineNo === l.lineNo);
      return mine
        ? { lineNo: l.lineNo, on: true, quantity: trimZeros(mine.quantity), rate: mine.rate }
        : { lineNo: l.lineNo, on: false, quantity: "", rate: "" };
    }),
  );
  const identity = useRequestIdentity();
  const intra = source.supplyType === "intra";
  const isReturn = reason === "return";

  const byNo = useMemo(() => new Map(source.lines.map((l) => [l.lineNo, l])), [source.lines]);
  const amounts = useMemo(
    () =>
      lines.map((d): LineAmounts | null => {
        const l = byNo.get(d.lineNo);
        if (!d.on || !l) return null;
        const qty = parseFixed(d.quantity, 3), rate = parseFixed(d.rate, 2), disc = parseFixed(l.discountPct, 2), gst = parseFixed(l.gstRate, 2);
        if (qty === null || rate === null || disc === null || gst === null || qty <= BigInt(0) || rate <= BigInt(0)) return null;
        return computeLineOn(source.date, qty, rate, disc, gst, intra);
      }),
    [lines, byNo, intra, source.date],
  );
  const picked = lines.filter((d) => d.on);
  const totals = computeTotals(amounts.filter((a): a is LineAmounts => a !== null), source.reverseCharge);
  const canApprove = !!branchId && can(perms, k.resource, "APPROVE", branchId);

  // A ticked line starts with what is left to return at the invoice rate; for a price note, with the
  // invoice quantity and an empty rate, which is the difference per unit.
  const toggle = (lineNo: number, on: boolean) =>
    setLines((ls) =>
      ls.map((d) => {
        if (d.lineNo !== lineNo) return d;
        const l = byNo.get(lineNo)!;
        if (!on) return { ...d, on };
        return { ...d, on, quantity: d.quantity || trimZeros(isReturn ? l.returnLeft : l.quantity), rate: d.rate || (isReturn ? l.rate : "") };
      }),
    );
  const setLine = (lineNo: number, patch: Partial<LineDraft>) => setLines((ls) => ls.map((d) => (d.lineNo === lineNo ? { ...d, ...patch } : d)));

  // What would be saved: sent on save, and compared to find unsaved work.
  const body = {
    docId: source.id,
    noteDate,
    reason,
    notes,
    version: note?.version ?? 0,
    lines: picked.map((d) => ({ docLineNo: d.lineNo, quantity: d.quantity, rate: d.rate })),
  };

  const save = useMutation({
    mutationFn: async (approve: boolean) => {
      assertRequestIdentity(!note, identity.key);
      const { id } = note
        ? await call<{ id: string }>(note.id, "PUT", body)
        : await call<{ id: string }>("", "POST", body, { "Idempotency-Key": identity.key });
      if (!approve) return { id, number: null, approveError: null };
      try {
        const { number } = await call<{ number: string }>(`${id}/approve`, "POST");
        return { id, number, approveError: null };
      } catch (e) {
        return { id, number: null, approveError: e };
      }
    },
    onSuccess: ({ id, number, approveError }) => {
      refresh();
      if (approveError) toast.error(`Saved as a draft, but not approved: ${errorMessage(approveError)}`);
      else toast.success(number ? `${k.singular} ${number} approved.` : "Draft saved.");
      router.push(href(noteHref(k, id)));
    },
  });

  const errors = fieldErrors(save.error);
  const general = formError(save.error, [...FORM_FIELDS, ...Object.keys(errors).filter((e) => e.startsWith("lines."))]);
  const stale = save.error instanceof ApiError && save.error.code === "stale";
  // Line errors come back by position among the ticked lines.
  const lineError = (lineNo: number, f: string) => {
    const i = picked.findIndex((d) => d.lineNo === lineNo);
    return i < 0 ? undefined : errors[`lines.${i}.${f}`];
  };
  const p = source.party;

  // Unsaved work is kept when the working context changes, and asked about before leaving.
  const guard = useTrackedChanges(body, save.isSuccess);
  // Nothing is sent where the user may no longer make or edit this note.
  const submit = (approve: boolean) => {
    if (!note && !identity.ready) return;
    if (!branchGuard.blocked && !save.isPending) save.mutate(approve);
  };

  return (
    <form
      {...guard.formProps}
      className="space-y-6 pb-4"
      onSubmit={(e) => {
        e.preventDefault();
        submit(false);
      }}
      onKeyDown={(e) => {
        if (e.key === "Enter" && (e.target as HTMLElement).tagName === "INPUT") e.preventDefault();
      }}
    >
      {!note && <RequestIdentityAlert error={identity.error} onRetry={identity.retry} />}
      {stale ? (
        <Alert tone="error" title={`Someone else saved this ${k.noun} after you opened it`}>
          <p>Reload it to see their changes; what you typed here will be lost.</p>
          <Button type="button" variant="outline" size="sm" className="mt-2" onClick={onReload}>
            <RotateCw />
            Reload
          </Button>
        </Alert>
      ) : (
        general && <Alert tone="error">{general}</Alert>
      )}
      {branchGuard.revokedText && (
        <Alert tone="error" title="This entry cannot be saved here now">
          {branchGuard.revokedText}
        </Alert>
      )}
      {errors.docId && <Alert tone="error">{errors.docId}</Alert>}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)]">
        <Card>
          <CardHeader
            title={`Against ${k.doc.noun} ${source.number ?? ""}`}
            action={
              onChangeDoc && (
                <Button type="button" variant="ghost" size="sm" onClick={onChangeDoc}>
                  Change
                </Button>
              )
            }
          />
          <CardBody className="space-y-1 text-sm">
            <div className="font-medium">{p.name}</div>
            {addressText(p.address) && <div className="text-[0.8125rem] text-muted-foreground">{addressText(p.address)}</div>}
            <div className="flex flex-wrap items-center gap-2 pt-1 text-[0.8125rem]">
              {p.gstin ? <code>{p.gstin}</code> : <Badge tone="neutral">Unregistered</Badge>}
              <span className="text-muted-foreground">
                {formatDate(source.date)} · {source.branch}
              </span>
            </div>
            <div className="flex flex-wrap items-center gap-2 pt-2 text-[0.8125rem] text-muted-foreground">
              Place of supply {source.placeOfSupplyName} ({source.placeOfSupply})
              <Badge tone={intra ? "primary" : "neutral"}>{taxLabel(source.date, intra)}</Badge>
              {source.reverseCharge && <Badge tone="warning">Reverse charge</Badge>}
            </div>
          </CardBody>
        </Card>

        <Card>
          <CardHeader title={k.singular} description={note?.number ?? `The number is given when the ${k.noun} is approved.`} />
          <CardBody className="grid gap-4 sm:grid-cols-2">
            <Field label="Reason" htmlFor="note-reason" error={errors.reason}>
              <div id="note-reason" role="radiogroup" className="flex flex-col gap-1.5">
                {(Object.keys(source.reasons) as NoteReason[]).map((r) => (
                  <label key={r} className="flex items-center gap-2 text-sm">
                    <input
                      type="radio"
                      name="note-reason"
                      className="accent-primary"
                      checked={reason === r}
                      onChange={() => setReason(r)}
                    />
                    {source.reasons[r]}
                  </label>
                ))}
              </div>
            </Field>
            <Field label="Date" htmlFor="note-date" error={errors.noteDate}>
              <Input
                id="note-date"
                type="date"
                required
                min={source.date > yearDates.min ? source.date : yearDates.min}
                max={yearDates.max}
                value={noteDate}
                aria-invalid={!!errors.noteDate}
                onChange={(e) => setNoteDate(e.target.value)}
              />
            </Field>
            <p className="text-[0.8125rem] text-muted-foreground sm:col-span-2">
              {isReturn
                ? k.module === "sales"
                  ? "The returned goods come back into stock at the invoice branch, and the customer owes less."
                  : "The goods go out of stock at the bill branch, and you owe the supplier less."
                : "Only the amount changes; stock stays as it is. Enter the quantity it applies to and the difference per unit as the rate."}
            </p>
          </CardBody>
        </Card>
      </div>

      <Card className="overflow-visible">
        <CardHeader
          title="Lines"
          description={`Tick the lines of the ${k.doc.noun} this note covers. Discount and tax rate come from the ${k.doc.noun}.`}
        />
        {errors.lines && <p className="px-5 pt-2 text-[0.8125rem] text-destructive">{errors.lines}</p>}
        <div className="overflow-x-auto px-2 pb-2 pt-3">
          <table className="w-full min-w-[56rem] text-sm">
            <thead className="text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="w-8 px-2 py-2">
                  <span className="sr-only">Include</span>
                </th>
                <th className="px-2 py-2 font-medium">Line</th>
                <th className="w-32 px-2 py-2 text-right font-medium">{isReturn ? "Left to return" : "On the " + k.doc.noun}</th>
                <th className="w-28 px-2 py-2 text-right font-medium">Qty</th>
                <th className="w-32 px-2 py-2 text-right font-medium">{isReturn ? "Rate" : "Less per unit"}</th>
                <th className="w-20 px-2 py-2 text-right font-medium">{taxRateHeading(source.date)}</th>
                <th className="w-28 px-2 py-2 text-right font-medium">Taxable</th>
                <th className="w-28 px-2 py-2 text-right font-medium">{withTaxHeading(source.date)}</th>
              </tr>
            </thead>
            <tbody>
              {lines.map((d, i) => {
                const l = byNo.get(d.lineNo)!;
                const a = amounts[i];
                const done = isReturn ? parseFixed(l.returnLeft, 3) === BigInt(0) : parseFixed(l.creditLeft, 2) === BigInt(0);
                const cell = "h-9 px-2 text-[0.8125rem] text-right tabular-nums";
                return (
                  <tr key={d.lineNo} className={cn("border-t align-top", !d.on && "text-muted-foreground")}>
                    <td className="px-2 py-3">
                      <Checkbox
                        aria-label={`Include line ${l.lineNo}`}
                        checked={d.on}
                        disabled={done && !d.on}
                        onCheckedChange={(v) => toggle(d.lineNo, v === true)}
                      />
                    </td>
                    <td className="px-2 py-2.5">
                      <div className={cn(d.on && "text-foreground")}>{l.description}</div>
                      <div className="text-[0.75rem] text-muted-foreground">
                        HSN/SAC {l.hsn} · {trimZeros(l.quantity)} {l.unit} at ₹{formatAmount(l.rate)}
                        {Number(l.discountPct) > 0 && ` less ${trimZeros(l.discountPct)}%`} · value left ₹{formatAmount(l.creditLeft)}
                      </div>
                      <CellError text={lineError(d.lineNo, "docLineNo")} />
                    </td>
                    <td className="whitespace-nowrap px-2 py-2.5 text-right tabular-nums">
                      {trimZeros(isReturn ? l.returnLeft : l.quantity)} {l.unit}
                    </td>
                    <td className="px-2 py-1.5">
                      <Input
                        aria-label={`Line ${l.lineNo} quantity`}
                        className={cell}
                        inputMode="decimal"
                        disabled={!d.on}
                        value={d.quantity}
                        aria-invalid={!!lineError(d.lineNo, "quantity") || (d.on && parseFixed(d.quantity, 3) === null)}
                        onChange={(e) => setLine(d.lineNo, { quantity: e.target.value })}
                      />
                      <CellError text={lineError(d.lineNo, "quantity")} />
                    </td>
                    <td className="px-2 py-1.5">
                      <Input
                        aria-label={`Line ${l.lineNo} rate`}
                        className={cell}
                        inputMode="decimal"
                        placeholder="0.00"
                        disabled={!d.on}
                        value={d.rate}
                        aria-invalid={!!lineError(d.lineNo, "rate") || (d.on && d.rate !== "" && parseFixed(d.rate, 2) === null)}
                        onChange={(e) => setLine(d.lineNo, { rate: e.target.value })}
                        onBlur={() => {
                          const v = parseFixed(d.rate, 2);
                          if (v !== null) setLine(d.lineNo, { rate: formatFixed(v, 2) });
                        }}
                      />
                      <CellError text={lineError(d.lineNo, "rate")} />
                    </td>
                    <td className="px-2 py-2.5 text-right tabular-nums">{trimZeros(l.gstRate)}%</td>
                    <td className="px-2 py-2.5 text-right tabular-nums">{a ? formatAmount(a.taxable) : "—"}</td>
                    <td className="px-2 py-2.5 text-right font-medium tabular-nums">{a ? formatAmount(a.total) : "—"}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </Card>

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_24rem]">
        <Card>
          <CardHeader title="Notes" description={`Printed on the ${k.noun}: what came back, or what was agreed.`} />
          <CardBody>
            <Textarea aria-label="Notes" rows={4} maxLength={1000} value={notes} aria-invalid={!!errors.notes} onChange={(e) => setNotes(e.target.value)} />
            {errors.notes && <p className="mt-1 text-[0.8125rem] text-destructive">{errors.notes}</p>}
          </CardBody>
        </Card>
        <Card>
          <CardBody className="space-y-2 text-sm">
            <TotalRow label="Taxable value" value={totals.subtotal} />
            {usesGST(source.date) && intra ? (
              <>
                <TotalRow label="CGST" value={totals.cgst} />
                <TotalRow label="SGST" value={totals.sgst} />
              </>
            ) : (
              <TotalRow label={taxLabel(source.date, intra)} value={intra ? totals.cgst : totals.igst} />
            )}
            {source.reverseCharge && <TotalRow label="Less GST under reverse charge" value={-(totals.cgst + totals.sgst + totals.igst)} muted />}
            <TotalRow label="Round off" value={totals.roundOff} muted />
            <div className="flex items-baseline justify-between border-t pt-3">
              <span className="font-semibold">Total</span>
              <span className="text-xl font-semibold tabular-nums">₹{formatAmount(totals.total)}</span>
            </div>
            <p className="text-[0.75rem] text-muted-foreground">{amountInWords(formatFixed(totals.total, 2))}</p>
            {picked.length > 0 && amounts.some((a, i) => lines[i].on && a === null) && (
              <p className="text-[0.75rem] text-destructive">Ticked lines with a missing or invalid quantity or rate are left out until fixed.</p>
            )}
          </CardBody>
        </Card>
      </div>

      <div className="sticky bottom-4 z-20">
        <Card className="flex flex-wrap items-center justify-end gap-2 px-4 py-3 shadow-lg">
          <span className="mr-auto text-[0.8125rem] text-muted-foreground">
            {note ? `Draft · saved by ${note.updatedBy ?? note.createdBy}` : picked.length === 0 ? "Tick at least one line" : "Not saved yet"}
          </span>
          <Link href={href(noteHref(k, note?.id ?? ""))} className={buttonClass("ghost")}>
            Cancel
          </Link>
          <Button type="submit" variant={canApprove ? "outline" : "primary"} disabled={picked.length === 0 || branchGuard.blocked || (!note && !identity.ready)} loading={save.isPending && save.variables === false}>
            Save draft
          </Button>
          {canApprove && (
            <Button type="button" loading={save.isPending && save.variables === true} disabled={save.isPending || picked.length === 0 || branchGuard.blocked || (!note && !identity.ready)} onClick={() => submit(true)}>
              Save and approve
            </Button>
          )}
        </Card>
      </div>
    </form>
  );
}

function TotalRow({ label, value, muted }: { label: string; value: bigint; muted?: boolean }) {
  return (
    <div className={cn("flex justify-between", muted && "text-muted-foreground")}>
      <span>{label}</span>
      <span className="tabular-nums">{formatAmount(value)}</span>
    </div>
  );
}

function CellError({ text }: { text?: string }) {
  return text ? <p className="mt-1 text-[0.75rem] leading-tight text-destructive">{text}</p> : null;
}
