"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Building2 } from "lucide-react";
import { toast } from "sonner";
import { useAdmin, useAdminCall, type Address } from "@/lib/admin";
import { ApiError, errorMessage } from "@/lib/api";
import { BRANCH_KIND_LABEL, type BranchKind } from "@/lib/types";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, EmptyState, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { formatDate, Loaded } from "./shared";

/*
 * Head office is an optional, company-specific classification of a branch (ORG-01). A company may
 * have no head office or one open head office. Nothing becomes the head office by itself: these
 * dialogs are the explicit, authorised way to give, move or remove the designation.
 */

export const HEAD_OFFICE_OPTIONAL = "Head Office is optional. You can operate through branches and assign a Head Office whenever required.";

export const CONVERT_TO_BRANCH =
  "Are you sure you want to convert this Head Office into a Branch? The company will continue without a Head Office. All existing records will be preserved.";

type Ref = { id: string; code: string; name: string };

/** The server asks to confirm closing or taking away a head office. */
export function needsHeadConfirm(err: unknown): err is ApiError {
  return err instanceof ApiError && err.status === 409 && err.code === "head_office_confirm";
}

/**
 * One head office designation a change takes away: the company, its branch and the change. A
 * confirmation sends back exactly the list the server named, so it never covers another branch.
 */
export type HeadRemoval = { companyId: string; branchId: string; change: "unmap" | "close" };
type HeadRemovalInfo = HeadRemoval & { company: string; code: string; name: string };

/** The exact list the server asks to confirm, and whether it changed since the last confirmation. */
export function headRemovals(err: unknown): { removals: HeadRemovalInfo[]; stale: boolean } | null {
  if (!needsHeadConfirm(err)) return null;
  const d = (err.details ?? {}) as { removals?: HeadRemovalInfo[]; stale?: boolean };
  return { removals: d.removals ?? [], stale: !!d.stale };
}

/** Only the ids and change go back to the server. */
const asConfirmation = (list: HeadRemovalInfo[]): HeadRemoval[] => list.map(({ companyId, branchId, change }) => ({ companyId, branchId, change }));

/** The server found another open head office and needs the replacement confirmed. */
function headExists(err: unknown): Ref | null {
  if (!(err instanceof ApiError) || err.status !== 409 || err.code !== "head_office_exists" || !err.fields) return null;
  return { id: err.fields.currentId, code: err.fields.currentCode, name: err.fields.currentName };
}

function ReasonField({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  return (
    <Field label="Reason (optional)" htmlFor="ho-reason" hint="Kept in the audit log with the change.">
      <Input id="ho-reason" maxLength={300} value={value} onChange={(e) => onChange(e.target.value)} />
    </Field>
  );
}

type DialogProps = {
  branch: Ref;
  /** The admin path of the company's branch list. */
  base: string;
  company?: string;
  /** Cancel, X or Escape: only this dialog closes; nothing is sent. */
  onClose: () => void;
  /** After the change was saved. Defaults to onClose. */
  onDone?: () => void;
};

/** Head office to ordinary branch. */
export function ConvertToBranchDialog({ branch, base, company, onClose, onDone = onClose }: DialogProps) {
  const { call, refresh } = useAdminCall();
  const [reason, setReason] = useState("");
  const save = useMutation({
    mutationFn: () => call(`${base}/${branch.id}/classification`, "PUT", { kind: "branch", reason }),
    onSuccess: () => {
      toast.success(`${branch.name} is now a branch${company ? ` of ${company}` : ""}. The company has no head office.`);
      refresh(true);
      onDone();
    },
  });
  return (
    <ConfirmDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Convert ${branch.name} into a branch?`}
      confirmLabel="Convert to branch"
      loading={save.isPending}
      onConfirm={() => save.mutate()}
    >
      <p>{CONVERT_TO_BRANCH}</p>
      <p>No other branch becomes the head office.</p>
      <ReasonField value={reason} onChange={setReason} />
      {save.error && <Alert tone="error">{errorMessage(save.error)}</Alert>}
    </ConfirmDialog>
  );
}

/** Branch to head office. When another head office is open, it asks again, showing both. */
export function MakeHeadOfficeDialog({ branch, base, company, onClose, onDone = onClose }: DialogProps) {
  const { call, refresh } = useAdminCall();
  const [reason, setReason] = useState("");
  const [current, setCurrent] = useState<Ref | null>(null);
  const save = useMutation({
    mutationFn: (replace: string | null) =>
      call(`${base}/${branch.id}/classification`, "PUT", { kind: "head_office", replaceHeadOfficeId: replace, reason }),
    onSuccess: (_, replace) => {
      toast.success(replace && current ? `${branch.name} is now the head office. ${current.name} is now a branch.` : `${branch.name} is now the head office.`);
      refresh(true);
      onDone();
    },
    onError: (e) => {
      const cur = headExists(e);
      if (cur) setCurrent(cur);
    },
  });
  const other = headExists(save.error);
  return (
    <ConfirmDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={current ? "Replace the head office?" : `Make ${branch.name} the head office?`}
      confirmLabel={current ? "Replace head office" : "Make head office"}
      loading={save.isPending}
      onConfirm={() => save.mutate(current?.id ?? null)}
    >
      {current ? (
        <>
          <dl className="grid grid-cols-[8rem_minmax(0,1fr)] gap-x-3 gap-y-1 text-foreground">
            <dt className="text-muted-foreground">Head office now</dt>
            <dd>
              {current.name} ({current.code})
            </dd>
            <dt className="text-muted-foreground">Proposed</dt>
            <dd>
              {branch.name} ({branch.code})
            </dd>
          </dl>
          <p>
            Both change together. {current.name} becomes an ordinary branch and {branch.name} becomes the head office. Both keep their ids, codes,
            GSTIN, addresses, business, users and every record.
          </p>
        </>
      ) : (
        <p>
          {branch.name} becomes the head office{company ? ` of ${company}` : ""}. It keeps its id, code, GSTIN, address, business, users and every record.
        </p>
      )}
      <ReasonField value={reason} onChange={setReason} />
      {save.error && !other && <Alert tone="error">{errorMessage(save.error)}</Alert>}
    </ConfirmDialog>
  );
}

/**
 * Asks before a save that closes or takes away a head office, naming each one, then repeats the
 * save confirming exactly those. When the head offices changed after the last confirmation, it
 * says so and shows the current list; nothing was changed in the meantime.
 */
export function HeadRemovalConfirm({
  error,
  loading,
  onConfirm,
  onCancel,
}: {
  error: unknown;
  loading?: boolean;
  onConfirm: (confirmed: HeadRemoval[]) => void;
  onCancel: () => void;
}) {
  const asked = headRemovals(error);
  if (!asked) return null;
  const { removals, stale } = asked;
  if (removals.length === 0) {
    return (
      <ConfirmDialog
        open
        onOpenChange={(o) => !o && onCancel()}
        title="The head offices changed"
        confirmLabel="Save again"
        loading={loading}
        onConfirm={() => onConfirm([])}
      >
        <p>Another change took effect after you confirmed. This save no longer takes away a head office, and nothing was changed yet.</p>
      </ConfirmDialog>
    );
  }
  return (
    <ConfirmDialog
      open
      onOpenChange={(o) => !o && onCancel()}
      title={removals.length > 1 ? "Remove these head office designations?" : "Remove the head office designation?"}
      confirmLabel="Remove designation"
      destructive
      loading={loading}
      onConfirm={() => onConfirm(asConfirmation(removals))}
    >
      {stale && (
        <Alert tone="error">The head offices changed after you confirmed, so nothing was changed. Check the list below before you confirm again.</Alert>
      )}
      <ul className="list-disc space-y-1 pl-5">
        {removals.map((r) => (
          <li key={r.branchId}>
            {r.name} ({r.code}) is the head office of {r.company}. {r.change === "close" ? "Closing it" : "Taking it away"} removes the designation.
          </li>
        ))}
      </ul>
      <p>
        {removals.length > 1 ? "Each company continues" : "The company continues"} without a head office, no other branch becomes one, and all records are
        kept.
      </p>
    </ConfirmDialog>
  );
}

type HeadOfficeRow = {
  group: string;
  companyId: string;
  company: string;
  companyActive: boolean;
  branchId: string;
  code: string;
  name: string;
  kind: BranchKind;
  isActive: boolean;
  address: Address;
  location: string;
  /** recorded: an administrator's audited change; setup: chosen with api -setup, before any user existed; unknown: no record. */
  origin: "recorded" | "setup" | "unknown";
  setBy?: string;
  setAt?: string;
  setHow?: string;
  setCause?: string;
  addedWithoutHeadOffice: boolean;
};

/** Every head office in the group, to review and correct one by one. Nothing changes by itself. */
export function HeadOfficeReview() {
  const list = useAdmin<{ headOffices: HeadOfficeRow[]; canEdit: boolean }>("group/head-offices");
  const [converting, setConverting] = useState<HeadOfficeRow | null>(null);
  return (
    <Card className="overflow-hidden">
      <CardHeader
        title="Head offices to review"
        description="Before 15 December 2026 the first branch mapped to a company could become its head office by itself. Check each one. Convert only the ones that are not real head offices; every record stays."
      />
      <Loaded query={list} rows={2}>
        {(data) =>
          data.headOffices.length === 0 ? (
            <CardBody>
              <EmptyState icon={<Building2 />} title="No head offices">No company of the group has a head office.</EmptyState>
            </CardBody>
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH>Group</TH>
                  <TH>Company</TH>
                  <TH>Branch</TH>
                  <TH>Classification</TH>
                  <TH>Location</TH>
                  <TH>Status</TH>
                  <TH>How it became head office</TH>
                  <TH>
                    <span className="sr-only">Action</span>
                  </TH>
                </tr>
              </THead>
              <tbody>
                {data.headOffices.map((h) => (
                  <TR key={h.branchId} className={cn(!h.isActive && "text-muted-foreground")}>
                    <TD className="text-[0.8125rem]">{h.group}</TD>
                    <TD>{h.company}</TD>
                    <TD>
                      <div className="font-medium">{h.name}</div>
                      <code className="text-[0.75rem] text-muted-foreground">{h.code}</code>
                    </TD>
                    <TD>
                      <Badge tone="primary">{BRANCH_KIND_LABEL[h.kind]}</Badge>
                    </TD>
                    <TD className="text-[0.8125rem]">
                      {h.location}
                      {(h.address.city || h.address.state) && (
                        <div className="text-muted-foreground">{[h.address.city, h.address.state].filter(Boolean).join(", ")}</div>
                      )}
                    </TD>
                    <TD>
                      <Badge tone={h.isActive ? "success" : "outline"}>{h.isActive ? "Open" : "Closed"}</Badge>
                    </TD>
                    <TD className="max-w-64 text-[0.8125rem]">
                      {h.origin === "recorded" ? (
                        <>
                          {h.setHow ? `${h.setHow[0].toUpperCase()}${h.setHow.slice(1)}` : "Made head office"} by {h.setBy || "an administrator"}
                          {h.setAt && `, ${formatDate(h.setAt)}`}
                          {h.setCause && <div className="text-muted-foreground">Reason: {h.setCause}</div>}
                        </>
                      ) : h.origin === "setup" ? (
                        <>
                          Chosen at first setup (api -setup){h.setAt && `, ${formatDate(h.setAt)}`}
                          <div className="text-muted-foreground">No user is named: the setup command runs before anyone signs in.</div>
                        </>
                      ) : (
                        <>Not recorded (unknown)</>
                      )}
                      {h.addedWithoutHeadOffice && (
                        <div className="text-muted-foreground">The company was added without a head office, so this branch became one later.</div>
                      )}
                    </TD>
                    <TD className="text-right">
                      {data.canEdit && (
                        <Button variant="outline" size="sm" onClick={() => setConverting(h)}>
                          Convert to branch
                        </Button>
                      )}
                    </TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          )
        }
      </Loaded>
      {converting && (
        <ConvertToBranchDialog
          branch={{ id: converting.branchId, code: converting.code, name: converting.name }}
          base={`group/companies/${converting.companyId}/branches`}
          company={converting.company}
          onClose={() => setConverting(null)}
        />
      )}
    </Card>
  );
}
