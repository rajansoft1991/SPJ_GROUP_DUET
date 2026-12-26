"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import {
  Building2,
  Lock,
  MapPin,
  Network,
  Pencil,
  Plus,
  Trash2,
} from "lucide-react";
import { toast } from "sonner";
import {
  useAdmin,
  useAdminCall,
  type GroupCompany,
  type GroupLocation,
  type GroupSetup,
  type BranchesResponse,
  type BranchRow,
  type Address,
} from "@/lib/admin";
import { BRANCH_KIND_LABEL } from "@/lib/types";
import { BranchDialog, BranchTypes } from "./organisation";
import { G7LocationReview } from "./g7-review";
import {
  HEAD_OFFICE_OPTIONAL,
  HeadOfficeReview,
  type HeadRemoval,
  HeadRemovalConfirm,
  needsHeadConfirm,
} from "./head-office";
import { errorMessage } from "@/lib/api";
import { STATES } from "@/lib/documents";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import {
  Checkbox,
  ConfirmDialog,
  EmptyState,
  FormDialog,
  Select,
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
import { useCompany } from "@/components/shell/context";
import { AdminPage, fieldErrors, formError, Loaded } from "./shared";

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

/** A page of the group setup, for group administrators only, with the setup loaded. */
export function GroupPage({
  title,
  description,
  children,
}: {
  title: string;
  description: string;
  children: (d: GroupSetup) => React.ReactNode;
}) {
  const { perms } = useCompany();
  const setup = useAdmin<GroupSetup>("group/", perms.groupAdmin);
  return (
    <AdminPage
      resource="admin.company"
      section="Group Business"
      title={title}
      description={description}
    >
      {!perms.groupAdmin ? (
        <Card className="mx-auto max-w-lg">
          <EmptyState
            icon={<Lock />}
            title="Only group administrators can open the group setup"
          />
        </Card>
      ) : (
        <Loaded query={setup} rows={8}>
          {children}
        </Loaded>
      )}
    </AdminPage>
  );
}

/** The whole group at a glance: its name and the tree from categories down to companies and their branches. */
export function GroupView() {
  return (
    <GroupPage
      title="Group Company"
      description="The group's name, and the whole tree from business categories down to companies and their branch locations. Each level is added and changed from its own page under Group Business."
    >
      {(d) => (
        <div className="space-y-6">
          <GroupNameCard d={d} />
          <WholeTree d={d} />
        </div>
      )}
    </GroupPage>
  );
}

export function GroupCompaniesView() {
  return (
    <GroupPage
      title="Company"
      description="The companies of the group, the types of business each runs under, and their locations."
    >
      {(d) => (
        <>
          <CompaniesView d={d} />
          <HeadOfficeReview />
        </>
      )}
    </GroupPage>
  );
}

export function GroupBranchesView() {
  return (
    <GroupPage
      title="Branch Location"
      description="The branch locations of every company in the group, the company that keeps each, and the business it runs there."
    >
      {(d) => (
        <>
          <BranchesView d={d} />
          <G7LocationReview />
        </>
      )}
    </GroupPage>
  );
}

function GroupNameCard({ d }: { d: GroupSetup }) {
  const { call, refresh } = useAdminCall();
  const [name, setName] = useState(d.group.name);
  const save = useMutation({
    mutationFn: () => call("group/", "PUT", { name }),
    onSuccess: () => {
      toast.success("Group name saved.");
      refresh(true);
    },
  });
  const errors = fieldErrors(save.error);
  return (
    <Card>
      <CardBody>
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate();
          }}
        >
          <div className="min-w-64 flex-1">
            <Field
              label="Group name"
              htmlFor="grp-name"
              error={errors.name ?? formError(save.error, ["name"])}
            >
              <Input
                id="grp-name"
                disabled={!d.canEdit}
                value={name}
                maxLength={80}
                onChange={(e) => setName(e.target.value)}
              />
            </Field>
          </div>
          <Badge tone="outline" className="mb-2 font-mono">
            {d.group.code}
          </Badge>
          {d.canEdit && (
            <Button
              type="submit"
              variant="outline"
              disabled={name.trim() === d.group.name}
              loading={save.isPending}
            >
              Save name
            </Button>
          )}
        </form>
      </CardBody>
    </Card>
  );
}

// ---------- Companies ----------

function allTypes(d: GroupSetup) {
  return d.categories.flatMap((c) =>
    c.subCategories.flatMap((s) =>
      s.types.map((t) => ({ ...t, path: `${c.name} › ${s.name}` })),
    ),
  );
}

/** All six levels at once: group, categories, sub-categories, types, the companies under each type, and their locations. */
function WholeTree({ d }: { d: GroupSetup }) {
  const companiesOf = (typeId: string) =>
    d.companies.filter((c) => c.types.some((t) => t.id === typeId));
  const untyped = d.companies.filter((c) => c.types.length === 0);
  return (
    <Card>
      <CardHeader
        title={d.group.name}
        description="Group of companies. A company with more than one type of business appears under each of them."
      />
      <CardBody className="pt-0">
        {d.categories.length === 0 && (
          <EmptyState icon={<Network />} title="No business categories yet" />
        )}
        <ul className="space-y-3">
          {d.categories.map((cat) => (
            <li key={cat.id}>
              <TreeLabel level="Business category" name={cat.name} />
              <ul className="ml-3 mt-2 space-y-2 border-l pl-4">
                {cat.subCategories.length === 0 && (
                  <li className="text-sm text-muted-foreground">
                    No sub-categories yet.
                  </li>
                )}
                {cat.subCategories.map((sub) => (
                  <li key={sub.id}>
                    <TreeLabel level="Sub-category" name={sub.name} />
                    <ul className="ml-3 mt-2 space-y-2 border-l pl-4">
                      {sub.types.length === 0 && (
                        <li className="text-sm text-muted-foreground">
                          No types of business yet.
                        </li>
                      )}
                      {sub.types.map((t) => {
                        const list = companiesOf(t.id);
                        return (
                          <li key={t.id}>
                            <TreeLabel level="Type of business" name={t.name} />
                            <ul className="ml-3 mt-2 space-y-2 border-l pl-4">
                              {list.length === 0 && (
                                <li className="text-sm text-muted-foreground">
                                  No companies yet.
                                </li>
                              )}
                              {list.map((c) => (
                                <TreeCompany
                                  key={c.id}
                                  c={c}
                                  shared={c.types.length > 1}
                                />
                              ))}
                            </ul>
                          </li>
                        );
                      })}
                    </ul>
                  </li>
                ))}
              </ul>
            </li>
          ))}
        </ul>
        {untyped.length > 0 && (
          <div className="mt-4 space-y-2">
            <p className="text-sm text-muted-foreground">
              Companies without a type of business:
            </p>
            <ul className="space-y-2">
              {untyped.map((c) => (
                <TreeCompany key={c.id} c={c} shared={false} />
              ))}
            </ul>
          </div>
        )}
      </CardBody>
    </Card>
  );
}

function TreeLabel({ level, name }: { level: string; name: string }) {
  return (
    <div className="flex flex-wrap items-baseline gap-2">
      <span className="text-sm font-medium">{name}</span>
      <span className="text-[0.75rem] text-muted-foreground">{level}</span>
    </div>
  );
}

function TreeCompany({
  c,
  shared,
  onLocations,
}: {
  c: GroupCompany;
  shared: boolean;
  onLocations?: () => void;
}) {
  return (
    <li className="rounded-lg border px-3 py-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <Building2 className="size-4 text-muted-foreground" />
          <span
            className={cn(
              "text-sm font-medium",
              c.status === "inactive" && "text-muted-foreground",
            )}
          >
            {c.shortName}
          </span>
          <span className="text-[0.75rem] text-muted-foreground">Company</span>
          {shared && <Badge tone="primary">{c.types.length} types</Badge>}
          {c.status === "inactive" && <Badge tone="outline">Closed</Badge>}
        </div>
        {onLocations && (
          <Button variant="ghost" size="sm" onClick={onLocations}>
            <MapPin />
            Locations
          </Button>
        )}
      </div>
      <ul className="mt-2 flex flex-wrap gap-1.5">
        {!c.locations.some((l) => l.isActive) && (
          <li>
            <Badge tone="warning">No branch yet</Badge>
          </li>
        )}
        {c.locations.map((l) => (
          <li key={l.id}>
            <Badge
              tone={
                !l.isActive
                  ? "outline"
                  : l.kind === "head_office"
                    ? "primary"
                    : "neutral"
              }
            >
              {l.name} · {BRANCH_KIND_LABEL[l.kind]}
              {l.isActive && l.types.length > 0 && ` · ${l.types.join(", ")}`}
              {!l.isActive && " · closed"}
            </Badge>
          </li>
        ))}
      </ul>
    </li>
  );
}

/** The locations of any company of the group: head office, branches, plants, warehouses, stores. */
function LocationsDialog({
  d,
  company,
  onClose,
}: {
  d: GroupSetup;
  company: GroupCompany;
  onClose: () => void;
}) {
  const base = `group/companies/${company.id}/branches`;
  const list = useAdmin<BranchesResponse>(base);
  const [editing, setEditing] = useState<BranchRow | "new" | null>(null);
  const [choosing, setChoosing] = useState(false);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Locations of ${company.shortName}`}
      className="max-w-2xl"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Close
          </Button>
          {list.data?.canCreate && (
            <>
              <Button variant="outline" onClick={() => setChoosing(true)}>
                <MapPin />
                Choose group branches
              </Button>
              <Button onClick={() => setEditing("new")}>
                <Plus />
                Add location
              </Button>
            </>
          )}
        </>
      }
    >
      <Loaded query={list} rows={3}>
        {(data) =>
          data.branches.length === 0 ? (
            <EmptyState icon={<MapPin />} title="No locations yet" />
          ) : (
            <ul className="divide-y rounded-lg border">
              {data.branches.map((b) => (
                <li
                  key={b.id}
                  className={cn(
                    "flex items-start justify-between gap-3 px-3 py-2",
                    !b.isActive && "text-muted-foreground",
                  )}
                >
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2 text-sm">
                      <span className="font-medium">{b.name}</span>
                      <code className="text-[0.75rem] text-muted-foreground">
                        {b.code}
                      </code>
                      <Badge
                        tone={b.kind === "head_office" ? "primary" : "neutral"}
                      >
                        {BRANCH_KIND_LABEL[b.kind]}
                      </Badge>
                      {!b.isActive && <Badge tone="outline">Closed</Badge>}
                    </div>
                    <div className="text-[0.8125rem] text-muted-foreground">
                      {[b.address.line1, b.address.city, b.address.state]
                        .filter(Boolean)
                        .join(", ") || "No address yet"}
                    </div>
                    <div className="mt-1">
                      <BranchTypes names={b.types.map((t) => t.name)} />
                    </div>
                    {b.sharedWith.length > 0 && (
                      <div className="text-[0.75rem] text-muted-foreground">
                        Also used by {b.sharedWith.join(", ")}
                      </div>
                    )}
                  </div>
                  {data.canEdit && (
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label={`Edit ${b.name}`}
                      onClick={() => setEditing(b)}
                    >
                      <Pencil className="text-muted-foreground" />
                    </Button>
                  )}
                </li>
              ))}
            </ul>
          )
        }
      </Loaded>
      {editing && (
        <BranchDialog
          branch={editing === "new" ? null : editing}
          types={list.data?.companyTypes ?? []}
          base={base}
          company={company.shortName}
          canDesignate={!!list.data?.canDesignate}
          businessRuleEnforced={!!list.data?.businessRuleEnforced}
          onClose={() => setEditing(null)}
        />
      )}
      {choosing && (
        <CompanyBranchesDialog
          d={d}
          company={company}
          onClose={() => setChoosing(false)}
        />
      )}
    </FormDialog>
  );
}

function CompaniesView({ d }: { d: GroupSetup }) {
  const { call, refresh } = useAdminCall();
  const [adding, setAdding] = useState(false);
  const [typesOf, setTypesOf] = useState<GroupCompany | null>(null);
  const [closing, setClosing] = useState<GroupCompany | null>(null);
  const [locationsOf, setLocationsOf] = useState<GroupCompany | null>(null);
  const status = useMutation({
    mutationFn: ({ c, to }: { c: GroupCompany; to: "active" | "inactive" }) =>
      call(`group/companies/${c.id}/status`, "PUT", { status: to }),
    onSuccess: (_, { c, to }) => {
      toast.success(
        to === "active" ? `${c.shortName} reopened.` : `${c.shortName} closed.`,
      );
      refresh(true);
      setClosing(null);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const name = (code: string) =>
    d.modules.find((m) => m.code === code)?.name ?? code;

  return (
    <div className="space-y-4">
      {d.canEdit && (
        <div className="flex justify-end">
          <Button onClick={() => setAdding(true)}>
            <Plus />
            Add company
          </Button>
        </div>
      )}
      <Card className="overflow-hidden">
        <Table>
          <THead>
            <tr>
              <TH>Company</TH>
              <TH>Types of business</TH>
              <TH>Modules</TH>
              <TH className="text-right">Locations</TH>
              <TH>Status</TH>
              <TH className="w-56">
                <span className="sr-only">Actions</span>
              </TH>
            </tr>
          </THead>
          <tbody>
            {d.companies.map((c) => (
              <TR
                key={c.id}
                className={cn(
                  c.status === "inactive" && "text-muted-foreground",
                )}
              >
                <TD>
                  <div className="font-medium">
                    {c.shortName}
                    {c.id === d.current && (
                      <span className="text-[0.75rem] font-normal text-muted-foreground">
                        {" "}
                        · open now
                      </span>
                    )}
                  </div>
                  <div className="text-[0.75rem] text-muted-foreground">
                    <code>{c.code}</code> · {c.legalName}
                  </div>
                </TD>
                <TD>
                  <div className="flex flex-wrap gap-1">
                    {c.types.map((t) => (
                      <Badge
                        key={t.id}
                        tone={t.primary ? "primary" : "neutral"}
                      >
                        {t.name}
                      </Badge>
                    ))}
                  </div>
                </TD>
                <TD className="max-w-64 text-[0.8125rem]">
                  {c.modules.map(name).join(", ")}
                </TD>
                <TD className="text-right tabular-nums">
                  {c.branches > 0 ? (
                    c.branches
                  ) : (
                    <Badge tone="warning">No branch yet</Badge>
                  )}
                </TD>
                <TD>
                  <Badge tone={c.status === "active" ? "success" : "outline"}>
                    {c.status === "active" ? "Open" : "Closed"}
                  </Badge>
                </TD>
                <TD>
                  {d.canEdit && (
                    <div className="flex justify-end gap-1">
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => setTypesOf(c)}
                      >
                        Types
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => setLocationsOf(c)}
                      >
                        Locations
                      </Button>
                      {c.status === "active" ? (
                        c.id !== d.current && (
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => setClosing(c)}
                          >
                            Close
                          </Button>
                        )
                      ) : (
                        <Button
                          variant="ghost"
                          size="sm"
                          disabled={status.isPending}
                          onClick={() => status.mutate({ c, to: "active" })}
                        >
                          Reopen
                        </Button>
                      )}
                    </div>
                  )}
                </TD>
              </TR>
            ))}
          </tbody>
        </Table>
      </Card>
      <p className="text-[0.8125rem] text-muted-foreground">
        Locations (head office, branches, plants, warehouses, stores) can be
        added and changed here for any company. Users and the rest of a
        company&apos;s settings are managed after switching to that company.{" "}
        {HEAD_OFFICE_OPTIONAL} Mapping branches never makes one; open a
        location&apos;s Edit to make it the head office. A new company&apos;s
        chart of accounts and document numbering start the first time they are
        used.
      </p>
      {adding && <CompanyDialog d={d} onClose={() => setAdding(false)} />}
      {typesOf && (
        <TypesDialog d={d} company={typesOf} onClose={() => setTypesOf(null)} />
      )}
      {locationsOf && (
        <LocationsDialog
          d={d}
          company={locationsOf}
          onClose={() => setLocationsOf(null)}
        />
      )}
      {closing && (
        <ConfirmDialog
          open
          onOpenChange={(o) => !o && setClosing(null)}
          title={`Close ${closing.shortName}?`}
          confirmLabel="Close company"
          destructive
          loading={status.isPending}
          onConfirm={() => status.mutate({ c: closing, to: "inactive" })}
        >
          A closed company keeps all its records but no one can open it until it
          is reopened.
        </ConfirmDialog>
      )}
    </div>
  );
}

/** Ticks for the types of business, with one marked as the main type. */
function TypePicker({
  d,
  ids,
  primary,
  onChange,
  error,
}: {
  d: GroupSetup;
  ids: string[];
  primary: string;
  onChange: (ids: string[], primary: string) => void;
  error?: string;
}) {
  const types = allTypes(d);
  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">Types of business</legend>
      <p className="text-[0.8125rem] text-muted-foreground">
        They decide the company&apos;s modules. Mark one as the main type.
      </p>
      {error && <p className="text-[0.8125rem] text-destructive">{error}</p>}
      <ul className="max-h-64 divide-y overflow-y-auto rounded-lg border">
        {types.map((t) => {
          const on = ids.includes(t.id);
          return (
            <li
              key={t.id}
              className="flex items-center justify-between gap-3 px-3 py-2"
            >
              <div className="flex items-center gap-3">
                <Checkbox
                  id={`type-${t.id}`}
                  checked={on}
                  onCheckedChange={(v) => {
                    const next =
                      v === true
                        ? [...ids, t.id]
                        : ids.filter((x) => x !== t.id);
                    onChange(
                      next,
                      next.includes(primary) ? primary : (next[0] ?? ""),
                    );
                  }}
                />
                <label htmlFor={`type-${t.id}`} className="text-sm">
                  {t.name}
                  <span className="block text-[0.75rem] text-muted-foreground">
                    {t.path}
                  </span>
                </label>
              </div>
              {on && (
                <label className="flex items-center gap-1.5 text-[0.8125rem]">
                  <input
                    type="radio"
                    name="primary-type"
                    checked={primary === t.id}
                    onChange={() => onChange(ids, t.id)}
                  />
                  Main
                </label>
              )}
            </li>
          );
        })}
      </ul>
    </fieldset>
  );
}

/** The head office choices of a new company. Head office is optional and not chosen by default. */
const NO_HEAD_OFFICE = "none";
const NEW_HEAD_OFFICE = "new";

export function CompanyDialog({
  d,
  onClose,
}: {
  d: GroupSetup;
  onClose: () => void;
}) {
  const { call, refresh } = useAdminCall();
  const [code, setCode] = useState("");
  const [shortName, setShortName] = useState("");
  const [legalName, setLegalName] = useState("");
  const [taxId, setTaxId] = useState("");
  const [fy, setFy] = useState(4);
  const [ids, setIds] = useState<string[]>([]);
  const [primary, setPrimary] = useState("");
  const [hoLocation, setHoLocation] = useState(NO_HEAD_OFFICE);
  const [hoCode, setHoCode] = useState("");
  const [hoName, setHoName] = useState("Head office");
  const [hoCity, setHoCity] = useState("");
  const [hoState, setHoState] = useState("");
  const save = useMutation({
    mutationFn: () =>
      call("group/companies", "POST", {
        code,
        shortName,
        legalName,
        taxId,
        fiscalYearStart: fy,
        typeIds: ids,
        primaryTypeId: primary || null,
        headOffice:
          hoLocation === NO_HEAD_OFFICE
            ? null
            : hoLocation === NEW_HEAD_OFFICE
              ? { code: hoCode, name: hoName, city: hoCity, state: hoState }
              : { locationId: hoLocation },
      }),
    onSuccess: () => {
      toast.success(
        hoLocation === NO_HEAD_OFFICE
          ? `${shortName} added with no head office and no branch yet. Map branches to it from Branch Location, or with Locations here.`
          : `${shortName} added. Switch to it from the company menu to add branches and users.`,
      );
      refresh(true); // the company switcher lists it now
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  // New codes are checked as they are typed (CODE-LOCK-01); the server still decides on Add.
  const codeCheck = useCodeCheck(
    "company",
    code,
    "group/code-available?level=company",
  );
  const hoCheck = useCodeCheck(
    "branch",
    hoCode,
    hoLocation === NEW_HEAD_OFFICE
      ? "group/code-available?level=headOffice"
      : null,
  );
  // A new company may start only at a location no company keeps yet (G7).
  const freeLocations = d.locations.filter(
    (l) => l.companyId === null && l.companies.length === 0,
  );
  const general = formError(save.error, [
    "code",
    "shortName",
    "legalName",
    "taxId",
    "fiscalYearStart",
    "typeIds",
    "primaryTypeId",
    "headOffice.locationId",
    "headOffice.code",
    "headOffice.name",
    "headOffice.state",
  ]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title="Add a company"
      description={`It joins ${d.group.name}. Group administrators can open it straight away.`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="company-form" type="submit" loading={save.isPending}>
            Add company
          </Button>
        </>
      }
    >
      <form
        id="company-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          const codeOk = codeCheck.submit();
          const hoOk = hoLocation !== NEW_HEAD_OFFICE || hoCheck.submit();
          if (codeOk && hoOk) save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <div className="grid gap-4 sm:grid-cols-[8rem_minmax(0,1fr)]">
          <Field
            label="Code"
            htmlFor="co-code"
            error={codeCheck.error(errors.code)}
            hint={codeHint("company")}
          >
            <Input
              id="co-code"
              className="font-mono uppercase"
              required
              value={code}
              aria-invalid={!!codeCheck.error(errors.code)}
              onChange={(e) => setCode(e.target.value)}
              onBlur={codeCheck.flush}
            />
          </Field>
          <Field label="Short name" htmlFor="co-short" error={errors.shortName}>
            <Input
              id="co-short"
              required
              autoFocus
              maxLength={40}
              value={shortName}
              aria-invalid={!!errors.shortName}
              onChange={(e) => setShortName(e.target.value)}
            />
          </Field>
        </div>
        <Field label="Legal name" htmlFor="co-legal" error={errors.legalName}>
          <Input
            id="co-legal"
            required
            maxLength={160}
            value={legalName}
            aria-invalid={!!errors.legalName}
            onChange={(e) => setLegalName(e.target.value)}
          />
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field
            label="GSTIN / tax ID"
            htmlFor="co-tax"
            error={errors.taxId}
            hint="Optional"
          >
            <Input
              id="co-tax"
              className="font-mono uppercase"
              maxLength={20}
              value={taxId}
              onChange={(e) => setTaxId(e.target.value.toUpperCase())}
            />
          </Field>
          <Field
            label="Financial year starts in"
            htmlFor="co-fy"
            error={errors.fiscalYearStart}
          >
            <Select
              id="co-fy"
              value={fy}
              onChange={(e) => setFy(Number(e.target.value))}
            >
              {MONTHS.map((m, i) => (
                <option key={m} value={i + 1}>
                  {m}
                </option>
              ))}
            </Select>
          </Field>
        </div>
        <TypePicker
          d={d}
          ids={ids}
          primary={primary}
          error={errors.typeIds ?? errors.primaryTypeId}
          onChange={(i, p) => {
            setIds(i);
            setPrimary(p);
          }}
        />
        <Field
          label="Head office"
          htmlFor="co-ho-at"
          error={errors["headOffice.locationId"]}
          hint={HEAD_OFFICE_OPTIONAL}
        >
          <Select
            id="co-ho-at"
            value={hoLocation}
            onChange={(e) => setHoLocation(e.target.value)}
          >
            <option value={NO_HEAD_OFFICE}>No head office</option>
            <option value={NEW_HEAD_OFFICE}>Create a new head office</option>
            {freeLocations.length > 0 && (
              <optgroup label="Use an unassigned location as head office">
                {freeLocations.map((l) => (
                  <option key={l.id} value={l.id}>
                    {l.name} ({l.code})
                    {place(l.address) ? `, ${place(l.address)}` : ""}
                  </option>
                ))}
              </optgroup>
            )}
          </Select>
        </Field>
        {hoLocation === NO_HEAD_OFFICE && (
          <Alert tone="info">
            The company stays without a head office until an administrator makes
            one of its branches the head office. Bills, vouchers and stock need
            at least one branch, so map a branch to it next.
          </Alert>
        )}
        {hoLocation === NEW_HEAD_OFFICE && (
          <>
            <div className="grid gap-4 sm:grid-cols-[8rem_minmax(0,1fr)]">
              <Field
                label="Head office code"
                htmlFor="co-ho-code"
                error={hoCheck.error(errors["headOffice.code"])}
                hint={codeHint("branch")}
              >
                <Input
                  id="co-ho-code"
                  className="font-mono uppercase"
                  required
                  value={hoCode}
                  aria-invalid={!!hoCheck.error(errors["headOffice.code"])}
                  onChange={(e) => setHoCode(e.target.value)}
                  onBlur={hoCheck.flush}
                />
              </Field>
              <Field
                label="Head office name"
                htmlFor="co-ho"
                error={errors["headOffice.name"]}
              >
                <Input
                  id="co-ho"
                  required
                  maxLength={80}
                  value={hoName}
                  onChange={(e) => setHoName(e.target.value)}
                />
              </Field>
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="City" htmlFor="co-city">
                <Input
                  id="co-city"
                  maxLength={120}
                  value={hoCity}
                  onChange={(e) => setHoCity(e.target.value)}
                />
              </Field>
              <Field
                label="State"
                htmlFor="co-state"
                error={errors["headOffice.state"]}
                hint="GST depends on it."
              >
                <Select
                  id="co-state"
                  value={hoState}
                  onChange={(e) => setHoState(e.target.value)}
                >
                  <option value="">Choose…</option>
                  {STATES.filter((s) => s.code !== "96").map((s) => (
                    <option key={s.code} value={s.name}>
                      {s.name}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
          </>
        )}
      </form>
    </FormDialog>
  );
}

function TypesDialog({
  d,
  company,
  onClose,
}: {
  d: GroupSetup;
  company: GroupCompany;
  onClose: () => void;
}) {
  const { call, refresh } = useAdminCall();
  const [ids, setIds] = useState(company.types.map((t) => t.id));
  const [primary, setPrimary] = useState(
    company.types.find((t) => t.primary)?.id ?? "",
  );
  const save = useMutation({
    mutationFn: () =>
      call(`group/companies/${company.id}/types`, "PUT", {
        typeIds: ids,
        primaryTypeId: primary || null,
      }),
    onSuccess: () => {
      toast.success(`Types of ${company.shortName} saved.`);
      refresh(true);
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["typeIds", "primaryTypeId"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Types of business of ${company.shortName}`}
      description="Changing them changes which modules the company gets, unless its own settings switch a module on or off."
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={() => save.mutate()} loading={save.isPending}>
            <Building2 />
            Save types
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        {general && <Alert tone="error">{general}</Alert>}
        <TypePicker
          d={d}
          ids={ids}
          primary={primary}
          error={errors.typeIds ?? errors.primaryTypeId}
          onChange={(i, p) => {
            setIds(i);
            setPrimary(p);
          }}
        />
      </div>
    </FormDialog>
  );
}

const noAddress: Address = {
  line1: "",
  line2: "",
  city: "",
  state: "",
  postalCode: "",
};

/** Ticks for a list of choices, such as companies or branches. */
function TickList({
  legend,
  hint,
  items,
  ids,
  onChange,
  error,
}: {
  legend: string;
  hint?: string;
  items: { id: string; label: string; detail?: string; locked?: boolean }[];
  ids: string[];
  onChange: (ids: string[]) => void;
  error?: string;
}) {
  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">{legend}</legend>
      {hint && <p className="text-[0.8125rem] text-muted-foreground">{hint}</p>}
      {error && <p className="text-[0.8125rem] text-destructive">{error}</p>}
      {items.length === 0 ? (
        <p className="text-[0.8125rem] text-muted-foreground">
          Nothing to choose yet.
        </p>
      ) : (
        <ul className="max-h-72 divide-y overflow-y-auto rounded-lg border">
          {items.map((it) => (
            <li key={it.id} className="flex items-center gap-3 px-3 py-2">
              <Checkbox
                id={`tick-${it.id}`}
                checked={ids.includes(it.id)}
                disabled={it.locked}
                onCheckedChange={(v) =>
                  onChange(
                    v === true
                      ? [...ids, it.id]
                      : ids.filter((x) => x !== it.id),
                  )
                }
              />
              <label htmlFor={`tick-${it.id}`} className="text-sm">
                {it.label}
                {it.detail && (
                  <span className="block text-[0.75rem] text-muted-foreground">
                    {it.detail}
                  </span>
                )}
              </label>
            </li>
          ))}
        </ul>
      )}
    </fieldset>
  );
}

function place(a: Address) {
  return [a.city, a.state].filter(Boolean).join(", ");
}

/** The branch locations of the group, each kept by one company or unassigned (G7). */
function BranchesView({ d }: { d: GroupSetup }) {
  const { call, refresh } = useAdminCall();
  const [editing, setEditing] = useState<GroupLocation | "new" | null>(null);
  const [companiesOf, setCompaniesOf] = useState<GroupLocation | null>(null);
  const [deleting, setDeleting] = useState<GroupLocation | null>(null);
  const remove = useMutation({
    mutationFn: (l: GroupLocation) => call(`group/locations/${l.id}`, "DELETE"),
    onSuccess: (_, l) => {
      toast.success(`${l.name} deleted.`);
      refresh(true);
      setDeleting(null);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <div className="space-y-4">
      {d.canEdit && (
        <div className="flex justify-end">
          <Button onClick={() => setEditing("new")}>
            <Plus />
            Add branch
          </Button>
        </div>
      )}
      <Card className="overflow-hidden">
        {d.locations.length === 0 ? (
          <EmptyState icon={<MapPin />} title="No branches yet" />
        ) : (
          <Table>
            <THead>
              <tr>
                <TH>Branch</TH>
                <TH>Place</TH>
                <TH>Companies</TH>
                <TH className="w-56">
                  <span className="sr-only">Actions</span>
                </TH>
              </tr>
            </THead>
            <tbody>
              {d.locations.map((l) => {
                const open = l.companies.filter((c) => c.isActive);
                return (
                  <TR key={l.id}>
                    <TD>
                      <div className="font-medium">{l.name}</div>
                      <code className="text-[0.75rem] text-muted-foreground">
                        {l.code}
                      </code>
                    </TD>
                    <TD className="text-[0.8125rem]">
                      {place(l.address) || "—"}
                    </TD>
                    <TD>
                      <div className="flex flex-wrap gap-1">
                        {open.length === 0 && (
                          <span className="text-[0.8125rem] text-muted-foreground">
                            {l.companyId === null
                              ? "Unassigned"
                              : `${d.companies.find((c) => c.id === l.companyId)?.shortName ?? "Its company"}, closed`}
                          </span>
                        )}
                        {open.map((c) => (
                          <Badge
                            key={c.companyId}
                            tone={
                              c.kind === "head_office" ? "primary" : "neutral"
                            }
                          >
                            {c.shortName} · {BRANCH_KIND_LABEL[c.kind]}
                            {c.types.length > 0 && ` · ${c.types.join(", ")}`}
                          </Badge>
                        ))}
                      </div>
                    </TD>
                    <TD>
                      {d.canEdit && (
                        <div className="flex justify-end gap-1">
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => setCompaniesOf(l)}
                          >
                            Companies
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            aria-label={`Edit ${l.name}`}
                            onClick={() => setEditing(l)}
                          >
                            <Pencil className="text-muted-foreground" />
                          </Button>
                          {l.companies.length === 0 && (
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              aria-label={`Delete ${l.name}`}
                              onClick={() => setDeleting(l)}
                            >
                              <Trash2 className="text-muted-foreground" />
                            </Button>
                          )}
                        </div>
                      )}
                    </TD>
                  </TR>
                );
              })}
            </tbody>
          </Table>
        )}
      </Card>
      <p className="text-[0.8125rem] text-muted-foreground">
        Each branch location belongs to one company, which keeps its own code,
        name, address, stock, bill numbers, GSTIN and accounts there. Two
        companies at one address keep two separate locations, and a change to
        one never changes the other. An unassigned location becomes a
        company&apos;s own when that company is ticked. Taking a company off its
        location closes the branch; its records stay.
      </p>
      {editing && (
        <GroupBranchDialog
          d={d}
          location={editing === "new" ? null : editing}
          onClose={() => setEditing(null)}
        />
      )}
      {companiesOf && (
        <BranchCompaniesDialog
          d={d}
          location={companiesOf}
          onClose={() => setCompaniesOf(null)}
        />
      )}
      {deleting && (
        <ConfirmDialog
          open
          onOpenChange={(o) => !o && setDeleting(null)}
          title={`Delete ${deleting.name}?`}
          confirmLabel="Delete branch"
          destructive
          loading={remove.isPending}
          onConfirm={() => remove.mutate(deleting)}
        >
          No company has used this branch, so it can be removed. It moves to the
          Recycle Bin, where it can be restored.
        </ConfirmDialog>
      )}
    </div>
  );
}

/** Adds branch locations (one per ticked company, or one unassigned), or changes one location's name and address. */
export function GroupBranchDialog({
  d,
  location,
  onClose,
}: {
  d: GroupSetup;
  location: GroupLocation | null;
  onClose: () => void;
}) {
  const { call, refresh } = useAdminCall();
  const [code, setCode] = useState(location?.code ?? "");
  const [name, setName] = useState(location?.name ?? "");
  const [address, setAddress] = useState<Address>({
    ...noAddress,
    ...location?.address,
  });
  const [ids, setIds] = useState<string[]>([]);
  const save = useMutation({
    mutationFn: () =>
      location
        ? call(`group/locations/${location.id}`, "PUT", {
            code: location.code,
            name,
            address,
          })
        : call("group/locations", "POST", {
            code,
            name,
            address,
            companyIds: ids,
          }),
    onSuccess: () => {
      toast.success(location ? `${name} saved.` : `${name} added.`);
      refresh(true);
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const codeCheck = useCodeCheck(
    "branch",
    code,
    location ? null : "group/code-available?level=location",
  );
  const general = formError(save.error, [
    "code",
    "name",
    "companyIds",
    "address.line1",
    "address.line2",
    "address.city",
    "address.state",
    "address.postalCode",
  ]);
  const addr = (k: keyof Address) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setAddress((a) => ({ ...a, [k]: e.target.value }));
  const users =
    location?.companies.filter((c) => c.isActive).map((c) => c.shortName) ?? [];
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={location ? `Edit ${location.name}` : "Add a branch"}
      description={
        location
          ? undefined
          : "Each ticked company gets its own location with this code, name and address. Leave all unticked to keep one unassigned."
      }
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button
            form="group-branch-form"
            type="submit"
            loading={save.isPending}
          >
            {location ? "Save" : "Add branch"}
          </Button>
        </>
      }
    >
      <form
        id="group-branch-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (location || codeCheck.submit()) save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        {users.length > 1 && (
          <Alert tone="info">
            This changes the branch for {users.join(", ")}.
          </Alert>
        )}
        <div className="grid gap-4 sm:grid-cols-[8rem_minmax(0,1fr)]">
          <Field
            label="Code"
            htmlFor="gb-code"
            error={location ? errors.code : codeCheck.error(errors.code)}
            hint={location ? CODE_LOCKED : codeHint("branch")}
          >
            <Input
              id="gb-code"
              className="font-mono uppercase"
              required
              readOnly={!!location}
              aria-readonly={!!location}
              value={code}
              aria-invalid={
                !!(location ? errors.code : codeCheck.error(errors.code))
              }
              onChange={(e) => !location && setCode(e.target.value)}
              onBlur={() => !location && codeCheck.flush()}
            />
          </Field>
          <Field label="Name" htmlFor="gb-name" error={errors.name}>
            <Input
              id="gb-name"
              required
              autoFocus
              maxLength={80}
              value={name}
              aria-invalid={!!errors.name}
              onChange={(e) => setName(e.target.value)}
            />
          </Field>
        </div>
        <Field
          label="Address"
          htmlFor="gb-line1"
          error={errors["address.line1"]}
        >
          <Input
            id="gb-line1"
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
          <Field label="City" htmlFor="gb-city" error={errors["address.city"]}>
            <Input id="gb-city" value={address.city} onChange={addr("city")} />
          </Field>
          <Field
            label="State"
            htmlFor="gb-state"
            error={errors["address.state"]}
            hint="GST depends on it."
          >
            <Select
              id="gb-state"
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
            htmlFor="gb-pin"
            error={errors["address.postalCode"]}
          >
            <Input
              id="gb-pin"
              inputMode="numeric"
              value={address.postalCode}
              onChange={addr("postalCode")}
            />
          </Field>
        </div>
        {!location && (
          <TickList
            legend="Companies that keep this branch"
            items={d.companies
              .filter((c) => c.status === "active")
              .map((c) => ({ id: c.id, label: c.shortName, detail: c.code }))}
            ids={ids}
            onChange={setIds}
            error={errors.companyIds}
          />
        )}
      </form>
    </FormDialog>
  );
}

/** The company at a branch location: its owner, or one company for an unassigned location. */
function BranchCompaniesDialog({
  d,
  location,
  onClose,
}: {
  d: GroupSetup;
  location: GroupLocation;
  onClose: () => void;
}) {
  const { call, refresh } = useAdminCall();
  const [ids, setIds] = useState(
    location.companies.filter((c) => c.isActive).map((c) => c.companyId),
  );
  const save = useMutation({
    mutationFn: (confirmHeadOfficeRemoval: HeadRemoval[]) =>
      call(`group/locations/${location.id}/companies`, "PUT", {
        companyIds: ids,
        confirmHeadOfficeRemoval,
      }),
    onSuccess: () => {
      toast.success(`Companies at ${location.name} saved.`);
      refresh(true);
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = needsHeadConfirm(save.error)
    ? null
    : formError(save.error, ["companyIds"]);
  const headOf = new Set(
    location.companies
      .filter((c) => c.kind === "head_office" && c.isActive)
      .map((c) => c.companyId),
  );
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Companies at ${location.name}`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={() => save.mutate([])} loading={save.isPending}>
            Save companies
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        {general && <Alert tone="error">{general}</Alert>}
        <TickList
          legend="Companies"
          hint={
            (location.companyId === null
              ? "Tick one company: the location becomes its own. "
              : "This location belongs to one company; another company at the same address adds its own location. ") +
            "A ticked company opens here as an ordinary branch. A company taken off keeps its records here, and can be ticked again later. Taking off a company's head office removes its head office designation, after you confirm."
          }
          items={d.companies
            .filter(
              (c) =>
                (location.companyId === null
                  ? c.status === "active"
                  : c.id === location.companyId) || ids.includes(c.id),
            )
            .map((c) => ({
              id: c.id,
              label: c.shortName,
              detail: headOf.has(c.id) ? "Head office here" : c.code,
            }))}
          ids={ids}
          onChange={setIds}
          error={errors.companyIds}
        />
      </div>
      <HeadRemovalConfirm
        error={save.error}
        loading={save.isPending}
        onConfirm={(confirmed) => save.mutate(confirmed)}
        onCancel={() => save.reset()}
      />
    </FormDialog>
  );
}

/** The branch locations a company works at: its own, and unassigned ones it may take (G7). */
function CompanyBranchesDialog({
  d,
  company,
  onClose,
}: {
  d: GroupSetup;
  company: GroupCompany;
  onClose: () => void;
}) {
  const { call, refresh } = useAdminCall();
  const mine = (l: GroupLocation) =>
    l.companies.find((c) => c.companyId === company.id);
  const [ids, setIds] = useState(
    d.locations.filter((l) => mine(l)?.isActive).map((l) => l.id),
  );
  const save = useMutation({
    mutationFn: (confirmHeadOfficeRemoval: HeadRemoval[]) =>
      call(`group/companies/${company.id}/locations`, "PUT", {
        locationIds: ids,
        confirmHeadOfficeRemoval,
      }),
    onSuccess: () => {
      toast.success(`Branches of ${company.shortName} saved.`);
      refresh(true);
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = needsHeadConfirm(save.error)
    ? null
    : formError(save.error, ["locationIds"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Branches of ${company.shortName}`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={() => save.mutate([])} loading={save.isPending}>
            Save branches
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        {general && <Alert tone="error">{general}</Alert>}
        <TickList
          legend="Branch locations"
          hint={
            "Shown are this company's own locations and unassigned ones; an unassigned location you tick becomes this company's. Every location you tick opens as an ordinary branch, with its own stock and bill numbers; the order makes no difference. Taking one off closes it for this company; its records stay. " +
            HEAD_OFFICE_OPTIONAL
          }
          items={d.locations
            .filter(
              (l) =>
                l.companyId === company.id || l.companyId === null || mine(l),
            )
            .map((l) => {
              const m = mine(l);
              const others = l.companies
                .filter((c) => c.companyId !== company.id && c.isActive)
                .map((c) => c.shortName);
              const head = m?.kind === "head_office" && m.isActive;
              return {
                id: l.id,
                label: `${l.name} (${l.code})`,
                detail: [
                  head ? "Head office" : "",
                  place(l.address),
                  others.length ? `Also ${others.join(", ")}` : "",
                ]
                  .filter(Boolean)
                  .join(" · "),
              };
            })}
          ids={ids}
          onChange={setIds}
          error={errors.locationIds}
        />
      </div>
      <HeadRemovalConfirm
        error={save.error}
        loading={save.isPending}
        onConfirm={(confirmed) => save.mutate(confirmed)}
        onCancel={() => save.reset()}
      />
    </FormDialog>
  );
}
