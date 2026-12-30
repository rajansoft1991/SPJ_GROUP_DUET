"use client";

import { useState } from "react";
import { Tags } from "lucide-react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { useMasters, useMastersCall } from "@/lib/masters";
import { appliedSkipCounts } from "@/lib/geography-applied";
import { istDateTime } from "@/lib/refcat";
import { Button } from "@/components/ui/button";
import { EmptyState, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { Loaded } from "@/components/admin/shared";
import { MasterPage } from "./frame";
import { useMasterScope } from "./scope";

/**
 * GEO-01: preview and apply of the India geography package for the group. The preview writes nothing
 * to the masters. Review files are shown and never applied. The full package is previewed with the
 * api -geography-preview command.
 */
type Count = { state: string; catalogue: string; rows: number; additions: number; existing: number; enrichments: number; conflicts: number; review: number };
type Note = { file: string; line: number; catalogue: string; code: string; name: string; action: string; reason: string; source?: string; confidence?: string; linkBasis?: string; parent?: string; pin?: string };
type Applied = { added: number; existingEnriched: number; skippedConflict: number; skippedConflicts?: number; skippedReview?: number };
type Summary = { files: Record<string, number>; reports?: Record<string, number>; counts: Count[]; rows: number; additions: number; existing: number; enrichments: number; conflicts: number; review: number; coordinateLinks: number; notes: Note[]; coordinateNotes?: Note[]; applied?: Applied };

function confidenceLabel(v?: string) {
  if (!v) return "";
  return /^[0-9]/.test(v) ? v : v.toLowerCase();
}
type GeoImport = { id: string; package: string; sha256: string; status: string; summary: Summary; rowsTotal: number; rowsDone: number; createdAt: string; createdBy: string | null; appliedAt: string | null; appliedBy: string | null };

const STATUS: Record<string, string> = { PREVIEWED: "Previewed, not applied", APPLYING: "Apply interrupted; apply again to resume", APPLIED: "Applied", REFUSED: "Refused" };

export function GeographyImportView() {
  const { href } = useMasterScope();
  return (
    <MasterPage
      resource="master.geography"
      title="India geography import"
      description="Preview the India geography package, check additions, existing rows, enrichments and conflicts for each state, then apply it. Nothing is written before Apply."
      crumbs={[{ label: "Master Dashboard", href: href("masters") }, { label: "India geography import" }]}
    >
      <ImportBody />
    </MasterPage>
  );
}

function ImportBody() {
  const { base } = useMasterScope();
  const { refresh } = useMastersCall();
  const list = useMasters<{ imports: GeoImport[]; canApply: boolean }>("geography/imports");
  const [file, setFile] = useState<File | null>(null);
  const [shown, setShown] = useState<GeoImport | null>(null);
  const preview = useMutation({
    mutationFn: async () => {
      const body = new FormData();
      body.append("package", file as File);
      const res = await fetch(`/api/v1${base}/geography/imports`, { method: "POST", body, credentials: "include", headers: { "X-Requested-With": "XMLHttpRequest" } });
      const data = await res.json().catch(() => null);
      if (!res.ok) throw new Error(data?.error?.fields?.package ?? data?.error?.message ?? "The preview failed.");
      return data as GeoImport;
    },
    onSuccess: (d) => {
      setShown(d);
      toast.success("Preview ready. Nothing has been written to the masters.");
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const apply = useMutation({
    mutationFn: async (imp: GeoImport) => {
      const res = await fetch(`/api/v1${base}/geography/imports/${imp.id}/apply`, {
        method: "POST",
        credentials: "include",
        headers: { "X-Requested-With": "XMLHttpRequest", "Content-Type": "application/json" },
        body: JSON.stringify({ sha256: imp.sha256 }),
      });
      const data = await res.json().catch(() => null);
      if (!res.ok) throw new Error(data?.error?.message ?? "The apply failed.");
      return data as GeoImport;
    },
    onSuccess: (d) => {
      setShown(d);
      toast.success(d.status === "APPLIED" ? "The package is applied." : "The apply stopped. Apply again to resume.");
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <div className="space-y-4">
      <Loaded query={list}>
        {(d) => (
          <>
            {d.canApply ? (
              <Card className="space-y-3 p-4">
                <Field label="Package ZIP" htmlFor="geo-package" hint="Up to 512 MB. The browser request stops after 60 seconds. For the full India package use api -geography-preview, then api -geography-apply, on the server.">
                  <Input id="geo-package" type="file" accept=".zip" onChange={(e) => setFile(e.target.files?.[0] ?? null)} />
                </Field>
                <Button disabled={!file} loading={preview.isPending} onClick={() => preview.mutate()}>
                  Preview
                </Button>
              </Card>
            ) : (
              <Alert tone="info">Preview and apply need Create and Edit on Geography, given at the group itself.</Alert>
            )}
            {shown && <PreviewCard imp={shown} canApply={d.canApply} applying={apply.isPending} onApply={() => apply.mutate(shown)} />}
            <Card className="overflow-x-auto">
              {d.imports.length === 0 ? (
                <EmptyState icon={<Tags />} title="No imports yet">Preview a package to see it here.</EmptyState>
              ) : (
                <Table>
                  <THead>
                    <tr>
                      <TH>Package</TH>
                      <TH>Status</TH>
                      <TH>Rows</TH>
                      <TH>Previewed</TH>
                      <TH>Applied</TH>
                      <TH />
                    </tr>
                  </THead>
                  <tbody>
                    {d.imports.map((i) => (
                      <TR key={i.id}>
                        <TD>{i.package}</TD>
                        <TD>
                          <Badge tone={i.status === "APPLIED" ? "success" : "neutral"}>{STATUS[i.status] ?? i.status}</Badge>
                        </TD>
                        <TD className="tabular-nums">
                          {i.rowsDone} / {i.rowsTotal}
                        </TD>
                        <TD className="whitespace-nowrap">
                          {i.createdBy ?? "Command line"}
                          <div className="text-muted-foreground tabular-nums">{istDateTime(i.createdAt)}</div>
                        </TD>
                        <TD className="whitespace-nowrap">
                          {i.appliedAt ? (
                            <>
                              {i.appliedBy ?? "Command line"}
                              <div className="text-muted-foreground tabular-nums">{istDateTime(i.appliedAt)}</div>
                            </>
                          ) : (
                            "—"
                          )}
                        </TD>
                        <TD>
                          <Button variant="ghost" size="sm" onClick={() => setShown(i)}>
                            Show
                          </Button>
                        </TD>
                      </TR>
                    ))}
                  </tbody>
                </Table>
              )}
            </Card>
          </>
        )}
      </Loaded>
    </div>
  );
}

function PreviewCard({ imp, canApply, applying, onApply }: { imp: GeoImport; canApply: boolean; applying: boolean; onApply: () => void }) {
  const s = imp.summary;
  return (
    <Card className="space-y-3 p-4" data-testid="geo-preview">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-semibold">{imp.package}</h2>
        <Badge tone={imp.status === "APPLIED" ? "success" : "neutral"}>{STATUS[imp.status] ?? imp.status}</Badge>
      </div>
      <p className="text-sm" data-testid="geo-totals">
        {s.rows} rows: {s.additions} to add, {s.existing} already saved, {s.enrichments} to fill empty fields, {s.conflicts} {s.conflicts === 1 ? "conflict" : "conflicts"}, {s.review}{" "}
        {s.review === 1 ? "review row" : "review rows"} (never applied).
        {s.coordinateLinks > 0 && ` ${s.coordinateLinks} ${s.coordinateLinks === 1 ? "row is" : "rows are"} placed under a district by coordinates.`}
      </p>
      {s.conflicts > 0 && imp.status !== "APPLIED" && <Alert tone="error">Conflicts are not written. The saved values, ids and links stay as they are. Correct them, then preview again.</Alert>}
      {imp.status === "APPLIED" && s.applied && (
        <p className="text-sm" data-testid="geo-applied">
          {(() => {
            const skip = appliedSkipCounts(s.applied, s.review);
            return `Applied: ${s.applied.added} added, ${s.applied.existingEnriched} already saved or filled, ${skip.conflicts} skipped as ${skip.conflicts === 1 ? "conflict" : "conflicts"}, ${skip.review} skipped as ${skip.review === 1 ? "review row" : "review rows"}.`;
          })()}
        </p>
      )}
      {s.review > 0 && <p className="text-sm text-muted-foreground">{s.review} review {s.review === 1 ? "row" : "rows"} counted and not staged.</p>}
      {s.reports && Object.keys(s.reports).length > 0 && (
        <p className="text-sm text-muted-foreground">
          Reports counted, not imported: {Object.entries(s.reports).map(([name, n]) => `${name} (${n})`).join(", ")}.
        </p>
      )}
      <div className="overflow-x-auto">
        <Table>
          <THead>
            <tr>
              <TH>State</TH>
              <TH>List</TH>
              <TH>Rows</TH>
              <TH>Add</TH>
              <TH>Existing</TH>
              <TH>Fill empty</TH>
              <TH>Conflicts</TH>
              <TH>Review</TH>
            </tr>
          </THead>
          <tbody>
            {s.counts.map((c) => (
              <TR key={`${c.state}|${c.catalogue}`}>
                <TD>{c.state || "—"}</TD>
                <TD>{c.catalogue.replace("_", " ")}</TD>
                <TD className="tabular-nums">{c.rows}</TD>
                <TD className="tabular-nums">{c.additions}</TD>
                <TD className="tabular-nums">{c.existing}</TD>
                <TD className="tabular-nums">{c.enrichments}</TD>
                <TD className="tabular-nums">{c.conflicts}</TD>
                <TD className="tabular-nums">{c.review}</TD>
              </TR>
            ))}
          </tbody>
        </Table>
      </div>
      {(s.coordinateNotes?.length ?? 0) > 0 && (
        <div className="overflow-x-auto">
          <h3 className="text-sm font-semibold">Post offices linked by coordinates (first {s.coordinateNotes!.length})</h3>
          <Table>
            <THead>
              <tr>
                <TH>File and line</TH>
                <TH>Entry</TH>
                <TH>Parent and PIN</TH>
                <TH>Result</TH>
              </tr>
            </THead>
            <tbody>
              {s.coordinateNotes!.map((n) => (
                <TR key={`coord|${n.file}|${n.line}`}>
                  <TD className="whitespace-nowrap">
                    {n.file}:{n.line}
                  </TD>
                  <TD>
                    <span className="font-mono">{n.code}</span> {n.name}
                  </TD>
                  <TD>
                    {n.parent || "—"}
                    {n.pin ? ` · PIN ${n.pin}` : ""}
                  </TD>
                  <TD>
                    {n.action === "REVIEW" ? "Review only" : n.action === "CONFLICT" ? "Conflict" : n.action === "ADD" ? "Add" : n.action === "ENRICH" ? "Fill empty" : "Existing"}
                    {n.reason && <div className="text-[0.75rem] text-muted-foreground">{n.reason}</div>}
                    <div className="text-[0.75rem] text-muted-foreground">Linked by coordinates</div>
                  </TD>
                </TR>
              ))}
            </tbody>
          </Table>
        </div>
      )}
      {s.notes.length > 0 && (
        <div className="overflow-x-auto">
          <h3 className="text-sm font-semibold">Conflicts, review rows, police map entries and coordinate links (first {s.notes.length})</h3>
          <Table>
            <THead>
              <tr>
                <TH>File and line</TH>
                <TH>Entry</TH>
                <TH>Result</TH>
                <TH>Source and confidence</TH>
              </tr>
            </THead>
            <tbody>
              {s.notes.map((n) => (
                <TR key={`${n.file}|${n.line}`}>
                  <TD className="whitespace-nowrap">
                    {n.file}:{n.line}
                  </TD>
                  <TD>
                    <span className="font-mono">{n.code}</span> {n.name}
                  </TD>
                  <TD>
                    {n.action === "REVIEW" ? "Review only" : n.action === "CONFLICT" ? "Conflict" : n.action === "ADD" ? "Add" : n.action === "ENRICH" ? "Fill empty" : "Existing"}
                    {n.reason && <div className="text-[0.75rem] text-muted-foreground">{n.reason}</div>}
                    {n.linkBasis === "COORDINATE" && <div className="text-[0.75rem] text-muted-foreground">Linked by coordinates{n.parent ? ` · ${n.parent}` : ""}{n.pin ? ` · PIN ${n.pin}` : ""}</div>}
                  </TD>
                  <TD>
                    {n.source ?? "—"}
                    {n.confidence ? ` · ${confidenceLabel(n.confidence)}` : ""}
                  </TD>
                </TR>
              ))}
            </tbody>
          </Table>
        </div>
      )}
      {canApply && (imp.status === "PREVIEWED" || imp.status === "APPLYING") && (
        <Button loading={applying} onClick={onApply}>
          {imp.status === "APPLYING" ? "Resume apply" : "Apply"}
        </Button>
      )}
    </Card>
  );
}
