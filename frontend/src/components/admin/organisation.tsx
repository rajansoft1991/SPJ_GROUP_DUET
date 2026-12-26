"use client";

import { BillingOffDialog } from "@/components/documents/billing-switch";
import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { MapPin, Pencil, Plus, Undo2 } from "lucide-react";
import { toast } from "sonner";
import {
  useAdmin,
  useAdminCall,
  type Address,
  type BranchesResponse,
  type BranchRow,
  type BranchType,
  type CompanySettings,
  type CostingMethod,
  type ModuleRow,
  COSTING_LABEL,
} from "@/lib/admin";
import { errorMessage } from "@/lib/api";
import {
  MODE_LABEL,
  type EInvoiceMode,
  type EInvoiceSecret,
  type EInvoiceSettings,
} from "@/lib/einvoice";
import {
  EWB_MODE_LABEL,
  type EWayBillMode,
  type EWayBillSettings,
} from "@/lib/ewaybill";
import { STATES } from "@/lib/documents";
import { BRANCH_KIND_LABEL, type BranchKind } from "@/lib/types";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { useCompany } from "@/components/shell/context";
import {
  Checkbox,
  ConfirmDialog,
  EmptyState,
  FormDialog,
  Select,
  Switch,
  Table,
  TD,
  TH,
  THead,
  TR,
} from "@/components/ui/controls";
import {
  Alert,
  Badge,
  Card,
  CardBody,
  CardHeader,
} from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { CODE_LOCKED, codeHint, useCodeCheck } from "@/lib/codes";
import {
  AdminPage,
  fieldErrors,
  formatDate,
  formError,
  Loaded,
} from "./shared";
import {
  ConvertToBranchDialog,
  HEAD_OFFICE_OPTIONAL,
  type HeadRemoval,
  HeadRemovalConfirm,
  MakeHeadOfficeDialog,
  needsHeadConfirm,
} from "./head-office";

/** DUET-FIX 13: a code may start with 0, but the GST portal refuses e-invoice and e-way bill numbers that do. */
export const EDOC_ZERO_NOTE =
  "A code starting with 0 makes every number of this branch start with 0, which the GST portal does not take for e-invoices or e-way bills.";

// ---------- Branches ----------

export function BranchesView() {
  const branches = useAdmin<BranchesResponse>("branches");
  const [editing, setEditing] = useState<BranchRow | "new" | null>(null);
  // DUET-FIX 14: Branch All Billing, with a reason when it is turned off.
  const [billingOff, setBillingOff] = useState<BranchRow | null>(null);
  const { call: billingCall, refresh: billingRefresh } = useAdminCall();
  const branchBilling = useMutation({
    mutationFn: ({
      b,
      enabled,
      reason,
    }: {
      b: BranchRow;
      enabled: boolean;
      reason?: string;
    }) =>
      billingCall(`branches/${b.id}/billing`, "PUT", {
        enabled,
        reason: reason ?? "",
      }),
    onSuccess: (_, v) => {
      toast.success(
        v.enabled
          ? `Billing is on again at ${v.b.name}.`
          : `Billing is off at ${v.b.name}.`,
      );
      setBillingOff(null);
      billingRefresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <AdminPage
      resource="admin.branch"
      title="Branches"
      description="Offices, plants, warehouses and stores. A role can be limited to one branch, so people there see only its work."
      actions={
        branches.data?.canCreate && (
          <Button onClick={() => setEditing("new")}>
            <Plus />
            Add location
          </Button>
        )
      }
    >
      <Loaded query={branches}>
        {(data) =>
          data.branches.length === 0 ? (
            <Card>
              <EmptyState icon={<MapPin />} title="No branch yet">
                A group admin maps a branch to this company from Group Business,
                Branch Location. {HEAD_OFFICE_OPTIONAL}
              </EmptyState>
            </Card>
          ) : (
            <Card className="overflow-hidden">
              <Table>
                <THead>
                  <tr>
                    <TH>Location</TH>
                    <TH>Kind</TH>
                    <TH>Business here</TH>
                    <TH>Address</TH>
                    <TH className="text-right">People limited here</TH>
                    <TH>Status</TH>
                    <TH className="w-12">
                      <span className="sr-only">Edit</span>
                    </TH>
                  </tr>
                </THead>
                <tbody>
                  {data.branches.map((b) => (
                    <TR
                      key={b.id}
                      className={cn(!b.isActive && "text-muted-foreground")}
                    >
                      <TD>
                        <div className="font-medium">{b.name}</div>
                        <code className="text-[0.75rem] text-muted-foreground">
                          {b.code}
                        </code>
                        {b.eDocumentNote && (
                          <div className="max-w-64 text-[0.75rem] text-warning">
                            {b.eDocumentNote}
                          </div>
                        )}
                      </TD>
                      <TD>
                        <Badge
                          tone={
                            b.kind === "head_office" ? "primary" : "neutral"
                          }
                        >
                          {BRANCH_KIND_LABEL[b.kind]}
                        </Badge>
                      </TD>
                      <TD>
                        <BranchTypes names={b.types.map((t) => t.name)} />
                      </TD>
                      <TD className="text-[0.8125rem]">
                        {[b.address.line1, b.address.city, b.address.state]
                          .filter(Boolean)
                          .join(", ") || "—"}
                      </TD>
                      <TD className="text-right tabular-nums">{b.users}</TD>
                      <TD>
                        <Badge tone={b.isActive ? "success" : "outline"}>
                          {b.isActive ? "Open" : "Closed"}
                        </Badge>
                        {b.billingEnabled === false && (
                          <div className="mt-1">
                            <Badge tone="danger">Billing off</Badge>
                          </div>
                        )}
                      </TD>
                      <TD>
                        {data.canEdit && (
                          <div className="flex items-center justify-end gap-1">
                            {b.billingEnabled === false ? (
                              <Button
                                variant="ghost"
                                size="sm"
                                loading={branchBilling.isPending}
                                onClick={() =>
                                  branchBilling.mutate({ b, enabled: true })
                                }
                              >
                                Turn billing on at {b.name}
                              </Button>
                            ) : (
                              <Button
                                variant="ghost"
                                size="sm"
                                onClick={() => setBillingOff(b)}
                              >
                                Turn billing off at {b.name}
                              </Button>
                            )}
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              aria-label={`Edit ${b.name}`}
                              onClick={() => setEditing(b)}
                            >
                              <Pencil className="text-muted-foreground" />
                            </Button>
                          </div>
                        )}
                      </TD>
                    </TR>
                  ))}
                </tbody>
              </Table>
            </Card>
          )
        }
      </Loaded>
      <BillingOffDialog
        open={!!billingOff}
        title={billingOff ? `Turn billing off at ${billingOff.name}?` : ""}
        effect="No bill can be made, or an unapproved bill changed, at this branch until billing is turned on again."
        pending={branchBilling.isPending}
        onCancel={() => setBillingOff(null)}
        onConfirm={(reason) =>
          billingOff &&
          branchBilling.mutate({ b: billingOff, enabled: false, reason })
        }
      />
      {editing && (
        <BranchDialog
          branch={editing === "new" ? null : editing}
          types={branches.data?.companyTypes ?? []}
          canDesignate={!!branches.data?.canDesignate}
          businessRuleEnforced={!!branches.data?.businessRuleEnforced}
          onClose={() => setEditing(null)}
        />
      )}
    </AdminPage>
  );
}

/** The types of business run at a branch, as small badges. */
export function BranchTypes({ names }: { names: string[] }) {
  if (names.length === 0)
    return (
      <span className="text-[0.8125rem] text-muted-foreground">
        Not ready for business entries
      </span>
    );
  return (
    <div className="flex flex-wrap gap-1">
      {names.map((n) => (
        <Badge key={n} tone="outline">
          {n}
        </Badge>
      ))}
    </div>
  );
}

const emptyAddress: Address = {
  line1: "",
  line2: "",
  city: "",
  state: "",
  postalCode: "",
};

/** The editable fields of a location, as sent and as saved. */
type BranchForm = {
  code: string;
  name: string;
  kind: BranchKind;
  address: Address;
  gstin: string;
  isActive: boolean;
  typeIds: string[];
  allTypes: boolean;
};
const sameForm = (a: BranchForm, b: BranchForm) =>
  JSON.stringify(a) === JSON.stringify(b);

/** Adds or edits a location. base is the admin path of the list: this company's, or another company's in the group setup. */
export function BranchDialog({
  branch,
  types,
  onClose,
  base = "branches",
  company,
  canDesignate = false,
  businessRuleEnforced = false,
}: {
  branch: BranchRow | null;
  /** The company's types of business, to tick the ones run at this branch. */
  types: BranchType[];
  onClose: () => void;
  base?: string;
  company?: string;
  /** Whether the caller may give or take away the head office designation. */
  canDesignate?: boolean;
  /** Whether entries at a branch need a ticked business (operational scope rule enforced). */
  businessRuleEnforced?: boolean;
}) {
  const { call, refresh } = useAdminCall();
  const [code, setCode] = useState(branch?.code ?? "");
  const [name, setName] = useState(branch?.name ?? "");
  const [kind, setKind] = useState<BranchKind>(branch?.kind ?? "branch");
  const [address, setAddress] = useState<Address>({
    ...emptyAddress,
    ...branch?.address,
  });
  const [gstin, setGstin] = useState(branch?.gstin ?? "");
  const [isActive, setIsActive] = useState(branch?.isActive ?? true);
  const [typeIds, setTypeIds] = useState<string[]>(
    branch?.types.map((t) => t.id) ?? [],
  );
  const [allTypes, setAllTypes] = useState(false);
  const [designate, setDesignate] = useState<"make" | "convert" | null>(null);
  // The branch as the server last accepted it (ORG-01 round 2): headings, prompts and the head office
  // actions use it, so a rename, a close or a removed designation saved in place shows at once,
  // without remounting the editor or touching newer unsaved edits.
  const [accepted, setAccepted] = useState(() => ({
    code: branch?.code ?? "",
    name: branch?.name ?? "",
    kind: branch?.kind ?? "branch",
    isActive: branch?.isActive ?? true,
  }));
  const isHead = accepted.kind === "head_office";
  // What is saved now, to tell unsaved edits apart (ORG-01 round 1): the head office actions save
  // only the classification, so they wait until the other edits are saved or discarded.
  const current: BranchForm = {
    code,
    name,
    kind,
    address: { ...emptyAddress, ...address },
    gstin,
    isActive,
    typeIds: [...typeIds].sort(),
    allTypes,
  };
  // The latest form, read when a save answers: the answer must never stand for edits made after it was sent.
  const latest = useRef(current);
  useEffect(() => {
    latest.current = current;
  });
  const [saved, setSaved] = useState<BranchForm>(() => ({
    code: branch?.code ?? "",
    name: branch?.name ?? "",
    kind: branch?.kind ?? "branch",
    address: { ...emptyAddress, ...branch?.address },
    gstin: branch?.gstin ?? "",
    isActive: branch?.isActive ?? true,
    typeIds: (branch?.types.map((t) => t.id) ?? []).sort(),
    allTypes: false,
  }));
  const dirty = !sameForm(current, saved);
  const discard = () => {
    setCode(saved.code);
    setName(saved.name);
    setKind(saved.kind);
    setAddress(saved.address);
    setGstin(saved.gstin);
    setIsActive(saved.isActive);
    setTypeIds(saved.typeIds);
    setAllTypes(saved.allTypes);
    save.reset();
  };
  const save = useMutation({
    // sent: the exact form as it was when Save was pressed (ORG-01 round 2). The request carries it,
    // and a success marks exactly it as saved, never the form as it is when the answer arrives.
    // stay: saved from the head office panel, so the dialog stays open for the head office action.
    // confirm: the head office designations the person confirmed taking away, exactly as the server named them.
    mutationFn: ({
      sent,
      confirm,
    }: {
      sent: BranchForm;
      confirm: HeadRemoval[];
      stay: boolean;
    }) =>
      branch
        ? call(`${base}/${branch.id}`, "PUT", {
            ...sent,
            typeIds: sent.allTypes ? [] : sent.typeIds,
            confirmHeadOfficeRemoval: confirm,
          })
        : call(base, "POST", {
            code: sent.code,
            name: sent.name,
            kind: sent.kind,
            address: sent.address,
            gstin: sent.gstin,
            typeIds: sent.allTypes ? [] : sent.typeIds,
            allTypes: sent.allTypes,
          }),
    onSuccess: (_, { sent, confirm, stay }) => {
      toast.success(branch ? `${sent.name} saved.` : `${sent.name} added.`);
      refresh(true); // the branch picker in the top bar lists branches too
      // Closing the head office also removed its designation: the location is an ordinary branch now.
      const kindNow: BranchKind =
        confirm.length > 0 && sent.kind === "head_office"
          ? "branch"
          : sent.kind;
      const savedNow = { ...sent, kind: kindNow };
      setSaved(savedNow);
      setAccepted({
        code: sent.code,
        name: sent.name,
        kind: kindNow,
        isActive: sent.isActive,
      });
      if (kindNow !== sent.kind)
        setKind((k) => (k === sent.kind ? kindNow : k));
      // Close only when nothing was changed after Save was pressed; otherwise those changes stay unsaved here.
      const later = !sameForm(latest.current, sent);
      if (!branch || (!stay && !later)) onClose();
      else if (later)
        toast.info(
          "Saved what you sent. Your later changes are not saved yet.",
        );
    },
  });
  const submit = (stay: boolean, confirm: HeadRemoval[] = []) => {
    if (save.isPending) return; // one write at a time, from the button or the keyboard
    save.mutate({
      sent: {
        ...current,
        address: { ...current.address },
        typeIds: [...current.typeIds],
        allTypes: current.allTypes,
      },
      confirm,
      stay,
    });
  };
  const errors = fieldErrors(save.error);
  // A new branch code is checked as it is typed (CODE-LOCK-01); an existing one is locked.
  const codeCheck = useCodeCheck(
    "branch",
    code,
    branch ? null : `${base}/code-available`,
  );
  const general = needsHeadConfirm(save.error)
    ? null
    : formError(save.error, [
        "code",
        "name",
        "kind",
        "isActive",
        "address.line1",
        "address.line2",
        "address.city",
        "address.state",
        "address.postalCode",
        "gstin",
        "typeIds",
        "allTypes",
      ]);
  const addr = (k: keyof Address) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setAddress((a) => ({ ...a, [k]: e.target.value }));
  // A new location is a branch unless head office is chosen on purpose. An existing location gets or
  // loses the head office designation only through Make head office or Convert to branch (ORG-01).
  const kindChoices = (Object.keys(BRANCH_KIND_LABEL) as BranchKind[]).filter(
    (k) =>
      branch
        ? isHead
          ? k === "head_office"
          : k !== "head_office"
        : k !== "head_office" || canDesignate,
  );

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={
        branch
          ? `Edit ${accepted.name}`
          : company
            ? `Add a location to ${company}`
            : "Add a location"
      }
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button
            form="branch-form"
            type="submit"
            loading={save.isPending}
            disabled={designate !== null}
          >
            {branch ? "Save" : "Add location"}
          </Button>
        </>
      }
    >
      <form
        id="branch-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (branch || codeCheck.submit()) submit(false);
        }}
      >
        {/* Editing waits while a save is on its way, so what is sent is what gets marked as saved. */}
        <fieldset
          disabled={save.isPending}
          className="m-0 min-w-0 space-y-4 border-0 p-0"
        >
          {general && <Alert tone="error">{general}</Alert>}
          <div className="grid gap-4 sm:grid-cols-[8rem_minmax(0,1fr)]">
            <Field
              label="Code"
              htmlFor="br-code"
              error={branch ? errors.code : codeCheck.error(errors.code)}
              hint={branch ? CODE_LOCKED : codeHint("branch")}
            >
              <Input
                id="br-code"
                className="font-mono uppercase"
                required
                readOnly={!!branch}
                aria-readonly={!!branch}
                value={code}
                aria-invalid={
                  !!(branch ? errors.code : codeCheck.error(errors.code))
                }
                onChange={(e) => !branch && setCode(e.target.value)}
                onBlur={() => !branch && codeCheck.flush()}
              />
              {!branch && /^0[A-Za-z0-9]{3}$/.test(code.trim()) && (
                <p className="mt-1 text-[0.75rem] text-warning">
                  {EDOC_ZERO_NOTE}
                </p>
              )}
            </Field>
            <Field label="Name" htmlFor="br-name" error={errors.name}>
              <Input
                id="br-name"
                required
                maxLength={80}
                autoFocus
                value={name}
                aria-invalid={!!errors.name}
                onChange={(e) => setName(e.target.value)}
              />
            </Field>
          </div>
          <Field
            label="Kind"
            htmlFor="br-kind"
            error={errors.kind}
            hint={
              isHead
                ? "This is the head office. Use Convert to branch below to remove the designation."
                : branch
                  ? undefined
                  : `New locations are branches by default. ${HEAD_OFFICE_OPTIONAL}`
            }
          >
            <Select
              id="br-kind"
              value={kind}
              disabled={isHead}
              aria-invalid={!!errors.kind}
              onChange={(e) => setKind(e.target.value as BranchKind)}
            >
              {kindChoices.map((k) => (
                <option key={k} value={k}>
                  {BRANCH_KIND_LABEL[k]}
                </option>
              ))}
            </Select>
          </Field>
          {branch && canDesignate && (
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3">
              <div className="min-w-0">
                <p className="text-sm font-medium">Head office</p>
                <p className="text-[0.8125rem] text-muted-foreground">
                  {isHead
                    ? "This location is the head office of the company."
                    : accepted.isActive
                      ? "Head office is optional. Make this location the head office only if it really is one."
                      : "Open this location first to make it the head office."}
                </p>
              </div>
              {isHead ? (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={dirty || save.isPending}
                  onClick={() => setDesignate("convert")}
                >
                  Convert to branch
                </Button>
              ) : (
                accepted.isActive && (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={dirty || save.isPending}
                    onClick={() => setDesignate("make")}
                  >
                    Make head office
                  </Button>
                )
              )}
              {(dirty || save.isPending) && (isHead || accepted.isActive) && (
                <div
                  role="status"
                  className="flex w-full flex-wrap items-center gap-2 border-t pt-3 text-[0.8125rem]"
                >
                  <span className="min-w-0 flex-1 text-muted-foreground">
                    You have unsaved changes. Save or discard them before
                    changing the head office.
                  </span>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={discard}
                    disabled={save.isPending}
                  >
                    Discard changes
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    loading={save.isPending}
                    onClick={() => submit(true)}
                  >
                    Save changes
                  </Button>
                </div>
              )}
            </div>
          )}
          <fieldset className="space-y-2">
            <legend className="text-sm font-medium">
              Business at this location
            </legend>
            <p className="text-[0.8125rem] text-muted-foreground">
              {errors.typeIds ? (
                <span className="text-destructive">{errors.typeIds}</span>
              ) : (
                <>
                  Tick the types of business this company runs here.{" "}
                  {businessRuleEnforced
                    ? "The business rule is on: sales invoices, quotations, orders, purchase bills, credit and debit notes and goods receipts can be entered or approved here only for a ticked business, and a location with none ticked takes none of them."
                    : "The business rule is off, so these ticks do not limit entries yet. When it is switched on, sales invoices, quotations, orders, purchase bills, credit and debit notes and goods receipts can be entered or approved here only for a ticked business."}{" "}
                  A head office is not needed for this.
                </>
              )}
            </p>
            {types.length === 0 ? (
              <p className="text-[0.8125rem] text-muted-foreground">
                This company has no types of business yet. Add them in Group
                Business, Company.
              </p>
            ) : (
              <>
                {canDesignate && (
                  <label className="flex items-center gap-2 text-sm">
                    <Checkbox
                      id="br-all-types"
                      checked={allTypes}
                      onCheckedChange={(v) => {
                        const on = v === true;
                        setAllTypes(on);
                        if (on) setTypeIds(types.map((t) => t.id));
                      }}
                    />
                    All types of this company now
                  </label>
                )}
                <ul className="grid gap-2 rounded-lg border p-3 sm:grid-cols-2">
                  {types.map((t) => (
                    <li key={t.id} className="flex items-center gap-2">
                      <Checkbox
                        id={`br-type-${t.id}`}
                        checked={typeIds.includes(t.id)}
                        onCheckedChange={(v) => {
                          setAllTypes(false);
                          setTypeIds((ids) =>
                            v === true
                              ? [...ids, t.id]
                              : ids.filter((x) => x !== t.id),
                          );
                        }}
                      />
                      <label htmlFor={`br-type-${t.id}`} className="text-sm">
                        {t.name}
                      </label>
                    </li>
                  ))}
                </ul>
              </>
            )}
          </fieldset>
          <Field
            label="Address"
            htmlFor="br-line1"
            error={errors["address.line1"]}
          >
            <Input
              id="br-line1"
              placeholder="Street and number"
              value={address.line1}
              onChange={addr("line1")}
            />
          </Field>
          <Input
            aria-label="Address line 2"
            placeholder="Area or landmark (optional)"
            value={address.line2}
            onChange={addr("line2")}
          />
          <div className="grid gap-4 sm:grid-cols-3">
            <Field
              label="City"
              htmlFor="br-city"
              error={errors["address.city"]}
            >
              <Input
                id="br-city"
                value={address.city}
                onChange={addr("city")}
              />
            </Field>
            <Field
              label="State"
              htmlFor="br-state"
              error={errors["address.state"]}
              hint="GST on invoices depends on it."
            >
              <Select
                id="br-state"
                value={address.state}
                onChange={(e) =>
                  setAddress((a) => ({ ...a, state: e.target.value }))
                }
              >
                <option value="">Choose…</option>
                {address.state &&
                  !STATES.some((s) => s.name === address.state) && (
                    <option value={address.state}>{address.state}</option>
                  )}
                {STATES.filter((s) => s.code !== "96").map((s) => (
                  <option key={s.code} value={s.name}>
                    {s.name}
                  </option>
                ))}
              </Select>
            </Field>
            <Field
              label="PIN code"
              htmlFor="br-pin"
              error={errors["address.postalCode"]}
            >
              <Input
                id="br-pin"
                inputMode="numeric"
                value={address.postalCode}
                onChange={addr("postalCode")}
              />
            </Field>
          </div>
          <Field
            label="GSTIN of this location (optional)"
            htmlFor="br-gstin"
            error={errors.gstin}
            hint="Only when this state has its own GST registration. Left empty, invoices use the company's GSTIN."
          >
            <Input
              id="br-gstin"
              className="font-mono uppercase"
              maxLength={15}
              value={gstin}
              aria-invalid={!!errors.gstin}
              onChange={(e) => setGstin(e.target.value.toUpperCase().trim())}
            />
          </Field>
          {branch && (
            <div className="flex items-start justify-between gap-4 rounded-lg border p-3">
              <div>
                <label htmlFor="br-active" className="text-sm font-medium">
                  Open
                </label>
                <p className="text-[0.8125rem] text-muted-foreground">
                  {errors.isActive ??
                    (isHead
                      ? "A closed location keeps its history but cannot be chosen for new work. Closing the head office removes its head office designation; no other branch becomes one."
                      : "A closed location keeps its history but cannot be chosen for new work.")}
                </p>
              </div>
              <Switch
                id="br-active"
                checked={isActive}
                onCheckedChange={setIsActive}
              />
            </div>
          )}
        </fieldset>
      </form>
      <HeadRemovalConfirm
        error={save.error}
        loading={save.isPending}
        onConfirm={(confirm) => {
          // The confirmation is for the request it answers, so it goes with that same submitted form.
          const v = save.variables;
          if (v && !save.isPending)
            save.mutate({ sent: v.sent, confirm, stay: v.stay });
        }}
        onCancel={() => save.reset()}
      />
      {branch && designate === "make" && (
        <MakeHeadOfficeDialog
          branch={{ id: branch.id, code: accepted.code, name: accepted.name }}
          base={base}
          company={company}
          onClose={() => setDesignate(null)}
          onDone={onClose}
        />
      )}
      {branch && designate === "convert" && (
        <ConvertToBranchDialog
          branch={{ id: branch.id, code: accepted.code, name: accepted.name }}
          base={base}
          company={company}
          onClose={() => setDesignate(null)}
          onDone={onClose}
        />
      )}
    </FormDialog>
  );
}

// ---------- Company settings and modules ----------

const MONTHS = [
  "January",
  "February",
  "March",
  "April",
  "May",
  "June",
  "July",
  "August",
  "September",
  "October",
  "November",
  "December",
];

export function CompanyView() {
  const settings = useAdmin<CompanySettings>("company");
  return (
    <AdminPage
      resource="admin.company"
      title="Company settings"
      description="Legal details, stock costing, e-invoicing, and which modules this company uses."
    >
      <Loaded query={settings} rows={8}>
        {(s) => (
          <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
            <div className="space-y-6">
              <DetailsCard key={JSON.stringify(s.company)} s={s} />
              <CostingCard key={s.company.costingMethod} s={s} />
              <CompanyBillingCard s={s} />
              <NegativeStockCard key={JSON.stringify(s.negativeStock)} s={s} />
              <EInvoiceSettingsCard
                key={JSON.stringify(s.einvoice.settings)}
                s={s}
              />
              <EWayBillSettingsCard
                key={JSON.stringify(s.ewaybill.settings)}
                s={s}
              />
              <TypesCard s={s} />
            </div>
            <ModulesCard s={s} />
          </div>
        )}
      </Loaded>
    </AdminPage>
  );
}

function DetailsCard({ s }: { s: CompanySettings }) {
  const c = s.company;
  const { call, refresh } = useAdminCall();
  const [legalName, setLegalName] = useState(c.legalName);
  const [shortName, setShortName] = useState(c.shortName);
  const [taxId, setTaxId] = useState(c.taxId ?? "");
  const [fiscalYearStart, setFiscalYearStart] = useState(c.fiscalYearStart);
  const dirty =
    legalName !== c.legalName ||
    shortName !== c.shortName ||
    taxId !== (c.taxId ?? "") ||
    fiscalYearStart !== c.fiscalYearStart;
  const save = useMutation({
    mutationFn: () =>
      call("company", "PUT", { legalName, shortName, taxId, fiscalYearStart }),
    onSuccess: () => {
      toast.success("Company details saved.");
      refresh(true);
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, [
    "legalName",
    "shortName",
    "taxId",
    "fiscalYearStart",
  ]);
  const ro = !s.canEdit;

  return (
    <Card>
      <CardHeader
        title="Details"
        description={`${c.code} · part of ${c.group} · since ${formatDate(c.createdAt)}`}
      />
      <CardBody>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate();
          }}
        >
          {general && <Alert tone="error">{general}</Alert>}
          <Field label="Legal name" htmlFor="co-legal" error={errors.legalName}>
            <Input
              id="co-legal"
              disabled={ro}
              value={legalName}
              maxLength={160}
              aria-invalid={!!errors.legalName}
              onChange={(e) => setLegalName(e.target.value)}
            />
          </Field>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              label="Short name"
              htmlFor="co-short"
              error={errors.shortName}
              hint="Shown in menus and the company switcher."
            >
              <Input
                id="co-short"
                disabled={ro}
                value={shortName}
                maxLength={40}
                aria-invalid={!!errors.shortName}
                onChange={(e) => setShortName(e.target.value)}
              />
            </Field>
            <Field label="GSTIN / tax ID" htmlFor="co-tax" error={errors.taxId}>
              <Input
                id="co-tax"
                className="font-mono uppercase"
                disabled={ro}
                value={taxId}
                maxLength={20}
                aria-invalid={!!errors.taxId}
                onChange={(e) => setTaxId(e.target.value.toUpperCase())}
              />
            </Field>
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              label="Financial year starts in"
              htmlFor="co-fy"
              error={errors.fiscalYearStart}
            >
              <Select
                id="co-fy"
                disabled={ro}
                value={fiscalYearStart}
                onChange={(e) => setFiscalYearStart(Number(e.target.value))}
              >
                {MONTHS.map((m, i) => (
                  <option key={m} value={i + 1}>
                    {m}
                  </option>
                ))}
              </Select>
            </Field>
            <Field
              label="Base currency"
              htmlFor="co-cur"
              hint="Fixed once the company has transactions."
            >
              <Input id="co-cur" disabled value={c.currency} />
            </Field>
          </div>
          {s.canEdit && (
            <div className="flex justify-end gap-2 pt-1">
              {dirty && (
                <Button
                  type="button"
                  variant="ghost"
                  onClick={() => {
                    setLegalName(c.legalName);
                    setShortName(c.shortName);
                    setTaxId(c.taxId ?? "");
                    setFiscalYearStart(c.fiscalYearStart);
                  }}
                >
                  Discard
                </Button>
              )}
              <Button type="submit" disabled={!dirty} loading={save.isPending}>
                Save details
              </Button>
            </div>
          )}
        </form>
      </CardBody>
    </Card>
  );
}

const COSTING_HELP: Record<CostingMethod, string> = {
  weighted_average:
    "Every unit of an item at a location costs the same: the average of what is in stock. Each receipt changes the average.",
  fifo: "Goods leave in the order they came in, so a sale or issue takes the cost of the oldest stock still on hand.",
};

function pairKey(branchId: string, typeId: string) {
  return `${branchId}:${typeId}`;
}

function NegativeStockCard({ s }: { s: CompanySettings }) {
  const { call, refresh } = useAdminCall();
  const start = new Set(
    s.negativeStock.exemptions.map((e) => pairKey(e.branchId, e.typeId)),
  );
  const [picked, setPicked] = useState(start);
  const dirty = [...picked].sort().join() !== [...start].sort().join();
  const save = useMutation({
    mutationFn: () =>
      call("company/negative-stock", "PUT", {
        exemptions: [...picked].map((k) => {
          const [branchId, typeId] = k.split(":");
          return { branchId, typeId };
        }),
      }),
    onSuccess: () => {
      toast.success("Negative stock exemptions saved.");
      refresh(true);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const toggle = (branchId: string, typeId: string, on: boolean) => {
    setPicked((prev) => {
      const next = new Set(prev);
      const k = pairKey(branchId, typeId);
      if (on) next.add(k);
      else next.delete(k);
      return next;
    });
  };
  return (
    <Card>
      <CardHeader
        title="Negative stock"
        description="Stock cannot go below zero unless this branch and Type of Business are allowed, or a user with the override right posts anyway."
      />
      <CardBody className="space-y-4">
        {s.negativeStock.branches.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            Map a Type of Business to a branch before allowing negative stock
            there.
          </p>
        ) : (
          <div className="space-y-4">
            {s.negativeStock.branches.map((b) => (
              <div key={b.id}>
                <p className="mb-2 text-sm font-medium">
                  {b.name}{" "}
                  <span className="font-mono text-muted-foreground">
                    {b.code}
                  </span>
                </p>
                <div className="space-y-2">
                  {b.types.map((t) => (
                    <label
                      key={t.id}
                      className="flex items-center gap-2 text-sm"
                    >
                      <Checkbox
                        checked={picked.has(pairKey(b.id, t.id))}
                        disabled={!s.canEdit}
                        onCheckedChange={(v) => toggle(b.id, t.id, v === true)}
                      />
                      Allow below zero for {t.name}
                    </label>
                  ))}
                </div>
              </div>
            ))}
          </div>
        )}
        {s.canEdit && dirty && (
          <div className="flex justify-end gap-2">
            <Button
              type="button"
              variant="ghost"
              onClick={() => setPicked(new Set(start))}
            >
              Discard
            </Button>
            <Button
              type="button"
              loading={save.isPending}
              onClick={() => save.mutate()}
            >
              Save exemptions
            </Button>
          </div>
        )}
      </CardBody>
    </Card>
  );
}

function CostingCard({ s }: { s: CompanySettings }) {
  const current = s.company.costingMethod;
  const { call, refresh } = useAdminCall();
  const [method, setMethod] = useState<CostingMethod>(current);
  const [confirming, setConfirming] = useState(false);
  const save = useMutation({
    mutationFn: () => call("company/costing", "PUT", { method }),
    onSuccess: () => {
      toast.success(
        `Stock is now costed by ${COSTING_LABEL[method].toLowerCase()}.`,
      );
      setConfirming(false);
      refresh(true);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <Card>
      <CardHeader
        title="Stock costing method"
        description="How the cost of goods sold, issued or moved is worked out."
      />
      <CardBody className="space-y-4">
        <Field label="Method" htmlFor="co-costing" hint={COSTING_HELP[method]}>
          <Select
            id="co-costing"
            disabled={!s.canEdit}
            value={method}
            onChange={(e) => setMethod(e.target.value as CostingMethod)}
          >
            {(Object.keys(COSTING_LABEL) as CostingMethod[]).map((m) => (
              <option key={m} value={m}>
                {COSTING_LABEL[m]}
              </option>
            ))}
          </Select>
        </Field>
        {s.canEdit && method !== current && (
          <div className="flex justify-end gap-2">
            <Button
              type="button"
              variant="ghost"
              onClick={() => setMethod(current)}
            >
              Discard
            </Button>
            <Button type="button" onClick={() => setConfirming(true)}>
              Change method
            </Button>
          </div>
        )}
      </CardBody>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={`Switch to ${COSTING_LABEL[method].toLowerCase()}?`}
        confirmLabel="Switch method"
        loading={save.isPending}
        onConfirm={() => save.mutate()}
      >
        <p>
          The new method applies to stock movements from now on. Costs already
          posted, and past reports, stay as they are.
        </p>
        {method === "fifo" ? (
          <p className="mt-2">
            Each item&apos;s stock at each location starts as one batch at its
            current average cost. New receipts then queue up behind it.
          </p>
        ) : (
          <p className="mt-2">
            The receipt batches are dropped, and each item carries on at the
            average of the stock it has now.
          </p>
        )}
      </ConfirmDialog>
    </Card>
  );
}

function EInvoiceSettingsCard({ s }: { s: CompanySettings }) {
  const cur = s.einvoice.settings;
  const secrets = s.einvoice.secrets;
  const { call, refresh } = useAdminCall();
  const [form, setForm] = useState<EInvoiceSettings>({
    ...cur,
    appliesFrom: cur.appliesFrom ?? "",
  });
  const set = <K extends keyof EInvoiceSettings>(
    k: K,
    v: EInvoiceSettings[K],
  ) => setForm((f) => ({ ...f, [k]: v }));
  const dirty =
    JSON.stringify({ ...cur, appliesFrom: cur.appliesFrom ?? "" }) !==
    JSON.stringify(form);
  const save = useMutation({
    mutationFn: () =>
      call("company/einvoice", "PUT", {
        ...form,
        appliesFrom: form.appliesFrom || null,
      }),
    onSuccess: () => {
      toast.success(
        form.enabled
          ? `E-invoicing is on, in ${MODE_LABEL[form.mode].toLowerCase()} mode.`
          : "E-invoicing settings saved.",
      );
      refresh(true);
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, [
    "enabled",
    "appliesFrom",
    "mode",
    "provider",
    "apiUrl",
    "clientId",
    "username",
  ]);
  const ro = !s.canEdit;
  const text =
    (k: "provider" | "apiUrl" | "clientId" | "username") =>
    (e: React.ChangeEvent<HTMLInputElement>) =>
      set(k, e.target.value);

  return (
    <Card>
      <CardHeader
        title="E-invoicing"
        description="IRN and signed QR from the GST portal for B2B and export invoices and credit notes."
        action={
          cur.enabled ? (
            <Badge tone={cur.mode === "sandbox" ? "warning" : "success"}>
              {MODE_LABEL[cur.mode]}
            </Badge>
          ) : (
            <Badge>Off</Badge>
          )
        }
      />
      <CardBody>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate();
          }}
        >
          {general && <Alert tone="error">{general}</Alert>}
          <div className="flex items-start justify-between gap-4 rounded-lg border p-3">
            <div>
              <label htmlFor="ei-on" className="text-sm font-medium">
                Report invoices for an IRN
              </label>
              <p className="text-[0.8125rem] text-muted-foreground">
                Needed once the company&apos;s turnover crosses the
                government&apos;s e-invoice limit.
              </p>
            </div>
            <Switch
              id="ei-on"
              disabled={ro}
              checked={form.enabled}
              onCheckedChange={(v) => set("enabled", v)}
            />
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              label="Applies to documents dated from"
              htmlFor="ei-from"
              error={errors.appliesFrom}
            >
              <Input
                id="ei-from"
                type="date"
                disabled={ro}
                value={form.appliesFrom ?? ""}
                onChange={(e) => set("appliesFrom", e.target.value)}
              />
            </Field>
            <Field label="Mode" htmlFor="ei-mode" error={errors.mode}>
              <Select
                id="ei-mode"
                disabled={ro}
                value={form.mode}
                onChange={(e) => set("mode", e.target.value as EInvoiceMode)}
              >
                {(Object.keys(MODE_LABEL) as EInvoiceMode[]).map((m) => (
                  <option key={m} value={m}>
                    {MODE_LABEL[m]}
                  </option>
                ))}
              </Select>
            </Field>
          </div>
          {form.mode === "sandbox" ? (
            <Alert title="Sandbox mode">
              Nothing goes to the GST portal. The IRN, acknowledgement and QR
              are made here so you can try the whole flow; prints say they are
              not valid.
            </Alert>
          ) : (
            <>
              <Alert title="Live mode needs a GSP connection">
                Enter the details your GSP (GST Suvidha Provider) gave you. The
                secret and password are never stored here: they are read from
                the server&apos;s settings under the names below.
              </Alert>
              <div className="grid gap-4 sm:grid-cols-2">
                <Field
                  label="GSP name"
                  htmlFor="ei-provider"
                  error={errors.provider}
                >
                  <Input
                    id="ei-provider"
                    disabled={ro}
                    maxLength={80}
                    value={form.provider}
                    onChange={text("provider")}
                  />
                </Field>
                <Field
                  label="API address"
                  htmlFor="ei-url"
                  error={errors.apiUrl}
                >
                  <Input
                    id="ei-url"
                    disabled={ro}
                    type="url"
                    placeholder="https://"
                    value={form.apiUrl}
                    onChange={text("apiUrl")}
                  />
                </Field>
                <Field
                  label="Client id"
                  htmlFor="ei-client"
                  error={errors.clientId}
                >
                  <Input
                    id="ei-client"
                    disabled={ro}
                    maxLength={120}
                    value={form.clientId}
                    onChange={text("clientId")}
                  />
                </Field>
                <Field
                  label="E-invoice user name"
                  htmlFor="ei-user"
                  error={errors.username}
                >
                  <Input
                    id="ei-user"
                    disabled={ro}
                    maxLength={80}
                    value={form.username}
                    onChange={text("username")}
                  />
                </Field>
              </div>
              <ul className="space-y-1.5 text-[0.8125rem]">
                {[
                  ["Client secret", secrets.clientSecret],
                  ["E-invoice password", secrets.password],
                ].map(([label, sec]) => {
                  const x = sec as EInvoiceSecret;
                  return (
                    <li
                      key={x.name}
                      className="flex flex-wrap items-center gap-2"
                    >
                      <span className="text-muted-foreground">
                        {label as string}:
                      </span>
                      <code>{x.name}</code>
                      <Badge tone={x.set ? "success" : "danger"}>
                        {x.set ? "Set on the server" : "Not set"}
                      </Badge>
                    </li>
                  );
                })}
              </ul>
            </>
          )}
          {s.canEdit && dirty && (
            <div className="flex justify-end gap-2">
              <Button
                type="button"
                variant="ghost"
                onClick={() =>
                  setForm({ ...cur, appliesFrom: cur.appliesFrom ?? "" })
                }
              >
                Discard
              </Button>
              <Button type="submit" loading={save.isPending}>
                Save
              </Button>
            </div>
          )}
        </form>
      </CardBody>
    </Card>
  );
}

function EWayBillSettingsCard({ s }: { s: CompanySettings }) {
  const cur = s.ewaybill.settings;
  const secrets = s.ewaybill.secrets;
  const { call, refresh } = useAdminCall();
  const [form, setForm] = useState<EWayBillSettings>(cur);
  const set = <K extends keyof EWayBillSettings>(
    k: K,
    v: EWayBillSettings[K],
  ) => setForm((f) => ({ ...f, [k]: v }));
  const dirty = JSON.stringify(cur) !== JSON.stringify(form);
  const save = useMutation({
    mutationFn: () => call("company/ewaybill", "PUT", form),
    onSuccess: () => {
      toast.success(
        form.enabled
          ? `E-way bills are on, in ${EWB_MODE_LABEL[form.mode].toLowerCase()} mode.`
          : "E-way bill settings saved.",
      );
      refresh(true);
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, [
    "enabled",
    "threshold",
    "mode",
    "provider",
    "apiUrl",
    "clientId",
    "username",
  ]);
  const ro = !s.canEdit;
  const text =
    (k: "provider" | "apiUrl" | "clientId" | "username" | "threshold") =>
    (e: React.ChangeEvent<HTMLInputElement>) =>
      set(k, e.target.value);

  return (
    <Card>
      <CardHeader
        title="E-way bills"
        description="E-way bill numbers from the e-way bill portal for invoices and stock transfers that move goods above the limit."
        action={
          cur.enabled ? (
            <Badge tone={cur.mode === "sandbox" ? "warning" : "success"}>
              {EWB_MODE_LABEL[cur.mode]}
            </Badge>
          ) : (
            <Badge>Off</Badge>
          )
        }
      />
      <CardBody>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate();
          }}
        >
          {general && <Alert tone="error">{general}</Alert>}
          <div className="flex items-start justify-between gap-4 rounded-lg border p-3">
            <div>
              <label htmlFor="ewb-on" className="text-sm font-medium">
                Make e-way bills
              </label>
              <p className="text-[0.8125rem] text-muted-foreground">
                Approved invoices and transfers then show an e-way bill panel.
              </p>
            </div>
            <Switch
              id="ewb-on"
              disabled={ro}
              checked={form.enabled}
              onCheckedChange={(v) => set("enabled", v)}
            />
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              label="Needed above (₹)"
              htmlFor="ewb-limit"
              error={errors.threshold}
              hint="Goods value; ₹50,000 in most states."
            >
              <Input
                id="ewb-limit"
                inputMode="decimal"
                disabled={ro}
                value={form.threshold}
                onChange={text("threshold")}
              />
            </Field>
            <Field label="Mode" htmlFor="ewb-mode-set" error={errors.mode}>
              <Select
                id="ewb-mode-set"
                disabled={ro}
                value={form.mode}
                onChange={(e) => set("mode", e.target.value as EWayBillMode)}
              >
                {(Object.keys(EWB_MODE_LABEL) as EWayBillMode[]).map((m) => (
                  <option key={m} value={m}>
                    {EWB_MODE_LABEL[m]}
                  </option>
                ))}
              </Select>
            </Field>
          </div>
          {form.mode === "sandbox" ? (
            <Alert title="Sandbox mode">
              Nothing goes to the e-way bill portal. Numbers and validity are
              made here so you can try the whole flow; prints say they are not
              valid.
            </Alert>
          ) : (
            <>
              <Alert title="Live mode needs a GSP connection">
                Enter the details your GSP gave you for the e-way bill API. The
                secret and password are read from the server&apos;s settings
                under the names below, never stored here.
              </Alert>
              <div className="grid gap-4 sm:grid-cols-2">
                <Field
                  label="GSP name"
                  htmlFor="ewb-provider"
                  error={errors.provider}
                >
                  <Input
                    id="ewb-provider"
                    disabled={ro}
                    maxLength={80}
                    value={form.provider}
                    onChange={text("provider")}
                  />
                </Field>
                <Field
                  label="API address"
                  htmlFor="ewb-url"
                  error={errors.apiUrl}
                >
                  <Input
                    id="ewb-url"
                    disabled={ro}
                    type="url"
                    placeholder="https://"
                    value={form.apiUrl}
                    onChange={text("apiUrl")}
                  />
                </Field>
                <Field
                  label="Client id"
                  htmlFor="ewb-client"
                  error={errors.clientId}
                >
                  <Input
                    id="ewb-client"
                    disabled={ro}
                    maxLength={120}
                    value={form.clientId}
                    onChange={text("clientId")}
                  />
                </Field>
                <Field
                  label="E-way bill user name"
                  htmlFor="ewb-user"
                  error={errors.username}
                >
                  <Input
                    id="ewb-user"
                    disabled={ro}
                    maxLength={80}
                    value={form.username}
                    onChange={text("username")}
                  />
                </Field>
              </div>
              <ul className="space-y-1.5 text-[0.8125rem]">
                {(
                  [
                    ["Client secret", secrets.clientSecret],
                    ["E-way bill password", secrets.password],
                  ] as const
                ).map(([label, x]) => (
                  <li
                    key={x.name}
                    className="flex flex-wrap items-center gap-2"
                  >
                    <span className="text-muted-foreground">{label}:</span>
                    <code>{x.name}</code>
                    <Badge tone={x.set ? "success" : "danger"}>
                      {x.set ? "Set on the server" : "Not set"}
                    </Badge>
                  </li>
                ))}
              </ul>
            </>
          )}
          {s.canEdit && dirty && (
            <div className="flex justify-end gap-2">
              <Button
                type="button"
                variant="ghost"
                onClick={() => setForm(cur)}
              >
                Discard
              </Button>
              <Button type="submit" loading={save.isPending}>
                Save
              </Button>
            </div>
          )}
        </form>
      </CardBody>
    </Card>
  );
}

function TypesCard({ s }: { s: CompanySettings }) {
  const { perms, href } = useCompany();
  return (
    <Card>
      <CardHeader
        title="Types of business"
        description="Set by the group. They decide which modules are on by default."
        action={
          perms.groupAdmin && (
            <Link
              href={href("admin/group-companies")}
              className={buttonClass("ghost", "sm")}
            >
              Change in Company
            </Link>
          )
        }
      />
      <CardBody>
        <ul className="space-y-2">
          {s.types.map((t) => (
            <li
              key={t.typeId}
              className="flex items-center justify-between gap-3 rounded-lg border px-3 py-2 text-sm"
            >
              <div>
                <div className="font-medium">{t.type}</div>
                <div className="text-[0.8125rem] text-muted-foreground">
                  {t.category} › {t.subCategory}
                </div>
              </div>
              {t.primary && <Badge tone="primary">Primary</Badge>}
            </li>
          ))}
        </ul>
      </CardBody>
    </Card>
  );
}

function ModulesCard({ s }: { s: CompanySettings }) {
  const { call, refresh } = useAdminCall();
  const save = useMutation({
    mutationFn: ({ m, value }: { m: ModuleRow; value: boolean | null }) =>
      call("company/modules", "PUT", { modules: { [m.code]: value } }),
    onSuccess: (_, { m, value }) => {
      toast.success(
        value === null
          ? `${m.name} now follows the types of business.`
          : `${m.name} switched ${value ? "on" : "off"}.`,
      );
      refresh(true); // menus change for everyone
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const busy = save.isPending ? save.variables?.m.code : null;

  return (
    <Card className="h-fit">
      <CardHeader
        title="Modules"
        description={
          s.canManageModules
            ? "Modules come from the types of business. Switch one on or off here to make an exception for this company."
            : "Modules come from the types of business. Only group administrators can switch them on or off."
        }
      />
      <CardBody className="pt-2">
        <ul className="divide-y">
          {s.modules.map((m) => {
            const locked = m.code === "admin";
            return (
              <li
                key={m.code}
                className="flex items-center justify-between gap-4 py-3"
              >
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <span
                      className={cn(
                        "text-sm font-medium",
                        !m.enabled && "text-muted-foreground",
                      )}
                    >
                      {m.name}
                    </span>
                    {m.override !== null && (
                      <Badge tone="warning">Set for this company</Badge>
                    )}
                  </div>
                  <p className="text-[0.8125rem] text-muted-foreground">
                    {locked
                      ? "Always on."
                      : m.inherited
                        ? `Part of ${m.sources.join(", ")}.`
                        : "Not part of this company's types of business."}
                  </p>
                </div>
                <div className="flex shrink-0 items-center gap-2">
                  {m.override !== null && s.canManageModules && !locked && (
                    <Button
                      variant="ghost"
                      size="sm"
                      disabled={!!busy}
                      onClick={() => save.mutate({ m, value: null })}
                      aria-label={`Let ${m.name} follow the types of business`}
                    >
                      <Undo2 />
                      Reset
                    </Button>
                  )}
                  <Switch
                    aria-label={`${m.name} module`}
                    checked={m.enabled}
                    disabled={!s.canManageModules || locked || !!busy}
                    onCheckedChange={(v) =>
                      save.mutate({ m, value: v === m.inherited ? null : v })
                    }
                  />
                </div>
              </li>
            );
          })}
        </ul>
      </CardBody>
    </Card>
  );
}

/** DUET-FIX 14: Company All Billing. Off holds billing in every branch of the company. */
function CompanyBillingCard({ s }: { s: CompanySettings }) {
  const on = s.company.billingEnabled !== false;
  const [asking, setAsking] = useState(false);
  const { call, refresh } = useAdminCall();
  const save = useMutation({
    mutationFn: ({ enabled, reason }: { enabled: boolean; reason?: string }) =>
      call("company/billing", "PUT", { enabled, reason: reason ?? "" }),
    onSuccess: (_, v) => {
      toast.success(
        v.enabled
          ? "Billing is on again for this company."
          : "Billing is off in every branch of this company.",
      );
      setAsking(false);
      refresh(true);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <Card>
      <CardHeader
        title="Billing"
        description="When billing is off, no branch of this company can make a bill or change an unapproved one. Approved bills stay as they are."
      />
      <CardBody className="flex flex-wrap items-center justify-between gap-3">
        <Badge tone={on ? "success" : "danger"}>
          {on ? "Billing on" : "Billing off"}
        </Badge>
        {s.canEdit &&
          (on ? (
            <Button variant="outline" onClick={() => setAsking(true)}>
              Turn billing off
            </Button>
          ) : (
            <Button
              loading={save.isPending}
              onClick={() => save.mutate({ enabled: true })}
            >
              Turn billing on
            </Button>
          ))}
      </CardBody>
      <BillingOffDialog
        open={asking}
        title="Turn billing off for this company?"
        effect="No branch of this company can make a bill, or change an unapproved bill, until billing is turned on again."
        pending={save.isPending}
        onCancel={() => setAsking(false)}
        onConfirm={(reason) => save.mutate({ enabled: false, reason })}
      />
    </Card>
  );
}
