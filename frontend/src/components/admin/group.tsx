"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Building2, FolderTree, Lock, MapPin, Network, Pencil, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import {
  useAdmin,
  useAdminCall,
  type GroupCategory,
  type GroupCompany,
  type GroupLocation,
  type GroupModule,
  type GroupSetup,
  type GroupSubCategory,
  type GroupType,
  type NodeLevel,
  type BranchesResponse,
  type BranchRow,
  type Address,
} from "@/lib/admin";
import { BRANCH_KIND_LABEL } from "@/lib/types";
import { BranchDialog, BranchTypes } from "./organisation";
import { errorMessage } from "@/lib/api";
import { STATES } from "@/lib/documents";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Checkbox, ConfirmDialog, EmptyState, FormDialog, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { AdminPage, fieldErrors, formError, Loaded, Segmented } from "./shared";

const LEVEL_WORD: Record<NodeLevel, string> = { category: "business category", subCategory: "sub-category", type: "type of business" };
const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

type Tab = "whole" | "tree" | "companies" | "branches";

/** The group's tree of business categories, sub-categories and types, and its companies. Group administrators only. */
export function GroupView() {
  const { perms } = useCompany();
  const [tab, setTab] = useState<Tab>("whole");
  const setup = useAdmin<GroupSetup>("group/", perms.groupAdmin);
  return (
    <AdminPage
      resource="admin.company"
      title="Group setup"
      description="The group's six levels: business categories, sub-categories, types of business, companies (each under one or more types) and their locations. Every level is added and changed here."
    >
      {!perms.groupAdmin ? (
        <Card className="mx-auto max-w-lg">
          <EmptyState icon={<Lock />} title="Only group administrators can open the group setup" />
        </Card>
      ) : (
        <Loaded query={setup} rows={8}>
          {(d) => (
            <div className="space-y-6">
              <GroupNameCard d={d} />
              <Segmented
                label="Show"
                value={tab}
                onChange={setTab}
                options={[
                  { value: "whole", label: "Whole tree" },
                  { value: "tree", label: "Categories and types", count: d.categories.length },
                  { value: "companies", label: "Companies", count: d.companies.length },
                  { value: "branches", label: "Branches", count: d.locations.length },
                ]}
              />
              {tab === "whole" ? (
                <WholeTree d={d} onTab={setTab} />
              ) : tab === "tree" ? (
                <TreeView d={d} />
              ) : tab === "companies" ? (
                <CompaniesView d={d} />
              ) : (
                <BranchesView d={d} />
              )}
            </div>
          )}
        </Loaded>
      )}
    </AdminPage>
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
            <Field label="Group name" htmlFor="grp-name" error={errors.name ?? formError(save.error, ["name"])}>
              <Input id="grp-name" disabled={!d.canEdit} value={name} maxLength={80} onChange={(e) => setName(e.target.value)} />
            </Field>
          </div>
          <Badge tone="outline" className="mb-2 font-mono">
            {d.group.code}
          </Badge>
          {d.canEdit && (
            <Button type="submit" variant="outline" disabled={name.trim() === d.group.name} loading={save.isPending}>
              Save name
            </Button>
          )}
        </form>
      </CardBody>
    </Card>
  );
}

// ---------- Tree ----------

type NodeEdit =
  | { mode: "new"; level: NodeLevel; parentId?: string; parentName?: string }
  | { mode: "edit"; level: NodeLevel; id: string; code: string; name: string; sortOrder: number };
type ModulesEdit =
  | { level: "category"; node: GroupCategory }
  | { level: "subCategory"; node: GroupSubCategory; above: string[]; aboveName: string }
  | { level: "type"; node: GroupType; above: string[]; aboveName: string };

/** A sub-category's resulting list: the category's list with its own changes. */
function subList(cat: GroupCategory, sub: GroupSubCategory, modules: GroupModule[]) {
  return modules.filter((m) => sub.modules[m.code] ?? cat.modules.includes(m.code)).map((m) => m.code);
}

function TreeView({ d }: { d: GroupSetup }) {
  const [editing, setEditing] = useState<NodeEdit | null>(null);
  const [mods, setMods] = useState<ModulesEdit | null>(null);
  const [deleting, setDeleting] = useState<{ level: NodeLevel; id: string; name: string } | null>(null);
  const name = (code: string) => d.modules.find((m) => m.code === code)?.name ?? code;

  const actions = (level: NodeLevel, node: { id: string; code: string; name: string; sortOrder: number }, onModules: () => void, add?: () => void) =>
    d.canEdit && (
      <div className="flex shrink-0 items-center gap-1">
        {add && (
          <Button variant="ghost" size="sm" onClick={add}>
            <Plus />
            {level === "category" ? "Sub-category" : "Type"}
          </Button>
        )}
        <Button variant="ghost" size="sm" onClick={onModules}>
          Modules
        </Button>
        <Button variant="ghost" size="icon-sm" aria-label={`Edit ${node.name}`} onClick={() => setEditing({ mode: "edit", level, ...node })}>
          <Pencil className="text-muted-foreground" />
        </Button>
        <Button variant="ghost" size="icon-sm" aria-label={`Delete ${node.name}`} onClick={() => setDeleting({ level, id: node.id, name: node.name })}>
          <Trash2 className="text-muted-foreground" />
        </Button>
      </div>
    );

  return (
    <div className="space-y-4">
      {d.canEdit && (
        <div className="flex justify-end">
          <Button onClick={() => setEditing({ mode: "new", level: "category" })}>
            <Plus />
            Add business category
          </Button>
        </div>
      )}
      {d.categories.length === 0 && (
        <Card>
          <EmptyState icon={<FolderTree />} title="No business categories yet" />
        </Card>
      )}
      {d.categories.map((cat) => (
        <Card key={cat.id}>
          <CardHeader
            title={cat.name}
            description={
              <>
                <code>{cat.code}</code> · Default modules: {cat.modules.map(name).join(", ") || "none"}
              </>
            }
            action={actions(
              "category",
              cat,
              () => setMods({ level: "category", node: cat }),
              () => setEditing({ mode: "new", level: "subCategory", parentId: cat.id, parentName: cat.name }),
            )}
          />
          <CardBody className="space-y-3 pt-0">
            {cat.subCategories.length === 0 && <p className="text-sm text-muted-foreground">No sub-categories yet.</p>}
            {cat.subCategories.map((sub) => {
              const list = subList(cat, sub, d.modules);
              return (
                <div key={sub.id} className="rounded-lg border">
                  <div className="flex flex-wrap items-start justify-between gap-2 border-b bg-muted/30 px-3 py-2">
                    <div className="min-w-0">
                      <div className="text-sm font-medium">{sub.name}</div>
                      <div className="text-[0.75rem] text-muted-foreground">
                        <code>{sub.code}</code>
                        <Changes changes={sub.modules} name={name} />
                      </div>
                    </div>
                    {actions(
                      "subCategory",
                      sub,
                      () => setMods({ level: "subCategory", node: sub, above: cat.modules, aboveName: cat.name }),
                      () => setEditing({ mode: "new", level: "type", parentId: sub.id, parentName: sub.name }),
                    )}
                  </div>
                  <ul className="divide-y">
                    {sub.types.length === 0 && <li className="px-3 py-2 text-sm text-muted-foreground">No types of business yet.</li>}
                    {sub.types.map((t) => (
                      <li key={t.id} className="flex flex-wrap items-start justify-between gap-2 px-3 py-2">
                        <div className="min-w-0">
                          <div className="flex flex-wrap items-center gap-2 text-sm">
                            <span className="font-medium">{t.name}</span>
                            <code className="text-[0.75rem] text-muted-foreground">{t.code}</code>
                            <Badge tone={t.companies ? "primary" : "outline"}>
                              {t.companies} {t.companies === 1 ? "company" : "companies"}
                            </Badge>
                          </div>
                          <div className="text-[0.75rem] text-muted-foreground">
                            Modules: {t.enabled.map(name).join(", ") || "none"}
                            <Changes changes={t.modules} name={name} />
                          </div>
                        </div>
                        {actions("type", t, () => setMods({ level: "type", node: t, above: list, aboveName: sub.name }))}
                      </li>
                    ))}
                  </ul>
                </div>
              );
            })}
          </CardBody>
        </Card>
      ))}
      {editing && <NodeDialog edit={editing} onClose={() => setEditing(null)} />}
      {mods && <ModulesDialog edit={mods} modules={d.modules} onClose={() => setMods(null)} />}
      {deleting && <DeleteNode node={deleting} onClose={() => setDeleting(null)} />}
    </div>
  );
}

function Changes({ changes, name }: { changes: Record<string, boolean>; name: (c: string) => string }) {
  const add = Object.keys(changes).filter((c) => changes[c]);
  const remove = Object.keys(changes).filter((c) => !changes[c]);
  if (add.length === 0 && remove.length === 0) return null;
  return (
    <span>
      {add.length > 0 && <> · adds {add.map(name).join(", ")}</>}
      {remove.length > 0 && <> · removes {remove.map(name).join(", ")}</>}
    </span>
  );
}

function NodeDialog({ edit, onClose }: { edit: NodeEdit; onClose: () => void }) {
  const { call, refresh } = useAdminCall();
  const [code, setCode] = useState(edit.mode === "edit" ? edit.code : "");
  const [name, setName] = useState(edit.mode === "edit" ? edit.name : "");
  const [sortOrder, setSortOrder] = useState(edit.mode === "edit" ? String(edit.sortOrder) : "0");
  const word = LEVEL_WORD[edit.level];
  const save = useMutation({
    mutationFn: () =>
      edit.mode === "edit"
        ? call(`group/nodes/${edit.level}/${edit.id}`, "PUT", { name, sortOrder: Number(sortOrder) || 0 })
        : call("group/nodes", "POST", { level: edit.level, parentId: edit.parentId ?? null, code, name, sortOrder: Number(sortOrder) || 0 }),
    onSuccess: () => {
      toast.success(edit.mode === "edit" ? `${name} saved.` : `${name} added.`);
      refresh(true);
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["code", "name", "sortOrder", "parentId"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={edit.mode === "edit" ? `Edit ${edit.name}` : `Add a ${word}`}
      description={edit.mode === "new" && edit.parentName ? `Under ${edit.parentName}.` : undefined}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="node-form" type="submit" loading={save.isPending}>
            {edit.mode === "edit" ? "Save" : "Add"}
          </Button>
        </>
      }
    >
      <form
        id="node-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        {errors.parentId && <Alert tone="error">{errors.parentId}</Alert>}
        <div className="grid gap-4 sm:grid-cols-[12rem_minmax(0,1fr)]">
          <Field label="Code" htmlFor="node-code" error={errors.code} hint={edit.mode === "edit" ? "Fixed" : "e.g. ECOMMERCE"}>
            <Input
              id="node-code"
              className="font-mono uppercase"
              required
              maxLength={30}
              disabled={edit.mode === "edit"}
              value={code}
              aria-invalid={!!errors.code}
              onChange={(e) => setCode(e.target.value.toUpperCase().replace(/[^A-Z0-9_]/g, "_"))}
            />
          </Field>
          <Field label="Name" htmlFor="node-name" error={errors.name}>
            <Input id="node-name" required autoFocus maxLength={80} value={name} aria-invalid={!!errors.name} onChange={(e) => setName(e.target.value)} />
          </Field>
        </div>
        <Field label="Position" htmlFor="node-sort" error={errors.sortOrder} hint="Lower numbers come first.">
          <Input id="node-sort" type="number" min={0} max={9999} className="w-32" value={sortOrder} onChange={(e) => setSortOrder(e.target.value)} />
        </Field>
      </form>
    </FormDialog>
  );
}

type Choice = "follow" | "add" | "remove";

function ModulesDialog({ edit, modules, onClose }: { edit: ModulesEdit; modules: GroupModule[]; onClose: () => void }) {
  const { call, refresh } = useAdminCall();
  const isCat = edit.level === "category";
  const [list, setList] = useState<Set<string>>(() => new Set(isCat ? edit.node.modules : []));
  const [choice, setChoice] = useState<Record<string, Choice>>(() => {
    if (isCat) return {};
    const out: Record<string, Choice> = {};
    for (const m of modules) {
      const v = edit.node.modules[m.code];
      out[m.code] = v === undefined ? "follow" : v ? "add" : "remove";
    }
    return out;
  });
  const save = useMutation({
    mutationFn: () => {
      const body: Record<string, boolean | null> = {};
      for (const m of modules) {
        body[m.code] = isCat ? list.has(m.code) : choice[m.code] === "follow" ? null : choice[m.code] === "add";
      }
      if (isCat) body.admin = true;
      return call(`group/nodes/${edit.level}/${edit.node.id}/modules`, "PUT", { modules: body });
    },
    onSuccess: () => {
      toast.success(`Modules of ${edit.node.name} saved.`);
      refresh(true); // menus change for the companies under it
      onClose();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Modules of ${edit.node.name}`}
      description={
        isCat
          ? "The default list for every company under this category. Sub-categories and types can add or remove modules."
          : `Follow ${edit.aboveName}, or make an exception here. A company can still switch a module on or off in its own settings.`
      }
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={() => save.mutate()} loading={save.isPending}>
            Save modules
          </Button>
        </>
      }
    >
      <ul className="divide-y">
        {modules.map((m) => {
          const locked = m.code === "admin";
          if (edit.level === "category") {
            return (
              <li key={m.code} className="flex items-center gap-3 py-2">
                <Checkbox
                  id={`mod-${m.code}`}
                  checked={locked || list.has(m.code)}
                  disabled={locked}
                  onCheckedChange={(v) =>
                    setList((s) => {
                      const n = new Set(s);
                      if (v === true) n.add(m.code);
                      else n.delete(m.code);
                      return n;
                    })
                  }
                />
                <label htmlFor={`mod-${m.code}`} className="text-sm">
                  {m.name}
                  {locked && <span className="text-muted-foreground"> · always on</span>}
                </label>
              </li>
            );
          }
          const inherited = edit.above.includes(m.code);
          return (
            <li key={m.code} className="flex items-center justify-between gap-3 py-2">
              <div className="min-w-0">
                <label htmlFor={`mod-${m.code}`} className="text-sm font-medium">
                  {m.name}
                </label>
                <p className="text-[0.75rem] text-muted-foreground">{inherited ? `On in ${edit.aboveName}` : `Off in ${edit.aboveName}`}</p>
              </div>
              <Select
                id={`mod-${m.code}`}
                className="w-44"
                disabled={locked}
                value={choice[m.code]}
                onChange={(e) => setChoice((c) => ({ ...c, [m.code]: e.target.value as Choice }))}
              >
                <option value="follow">Follow ({inherited ? "on" : "off"})</option>
                <option value="add">Always on here</option>
                <option value="remove">Always off here</option>
              </Select>
            </li>
          );
        })}
      </ul>
    </FormDialog>
  );
}

function DeleteNode({ node, onClose }: { node: { level: NodeLevel; id: string; name: string }; onClose: () => void }) {
  const { call, refresh } = useAdminCall();
  const del = useMutation({
    mutationFn: () => call(`group/nodes/${node.level}/${node.id}`, "DELETE"),
    onSuccess: () => {
      toast.success(`${node.name} deleted.`);
      refresh(true);
      onClose();
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      onClose();
    },
  });
  return (
    <ConfirmDialog open onOpenChange={(o) => !o && onClose()} title={`Delete ${node.name}?`} confirmLabel="Delete" destructive loading={del.isPending} onConfirm={() => del.mutate()}>
      Only an empty {LEVEL_WORD[node.level]} can be deleted: nothing under it, no company using it, and no role or grant tied to it.
    </ConfirmDialog>
  );
}

// ---------- Companies ----------

function allTypes(d: GroupSetup) {
  return d.categories.flatMap((c) => c.subCategories.flatMap((s) => s.types.map((t) => ({ ...t, path: `${c.name} › ${s.name}` }))));
}


/** All six levels at once: group, categories, sub-categories, types, the companies under each type, and their locations. */
function WholeTree({ d, onTab }: { d: GroupSetup; onTab: (t: Tab) => void }) {
  const [locationsOf, setLocationsOf] = useState<GroupCompany | null>(null);
  const companiesOf = (typeId: string) => d.companies.filter((c) => c.types.some((t) => t.id === typeId));
  const untyped = d.companies.filter((c) => c.types.length === 0);
  return (
    <Card>
      <CardHeader
        title={d.group.name}
        description="Group of companies. A company with more than one type of business appears under each of them."
        action={
          d.canEdit && (
            <div className="flex gap-1">
              <Button variant="ghost" size="sm" onClick={() => onTab("tree")}>
                Edit categories and types
              </Button>
              <Button variant="ghost" size="sm" onClick={() => onTab("companies")}>
                Edit companies
              </Button>
            </div>
          )
        }
      />
      <CardBody className="pt-0">
        {d.categories.length === 0 && <EmptyState icon={<Network />} title="No business categories yet" />}
        <ul className="space-y-3">
          {d.categories.map((cat) => (
            <li key={cat.id}>
              <TreeLabel level="Business category" name={cat.name} />
              <ul className="ml-3 mt-2 space-y-2 border-l pl-4">
                {cat.subCategories.length === 0 && <li className="text-sm text-muted-foreground">No sub-categories yet.</li>}
                {cat.subCategories.map((sub) => (
                  <li key={sub.id}>
                    <TreeLabel level="Sub-category" name={sub.name} />
                    <ul className="ml-3 mt-2 space-y-2 border-l pl-4">
                      {sub.types.length === 0 && <li className="text-sm text-muted-foreground">No types of business yet.</li>}
                      {sub.types.map((t) => {
                        const list = companiesOf(t.id);
                        return (
                          <li key={t.id}>
                            <TreeLabel level="Type of business" name={t.name} />
                            <ul className="ml-3 mt-2 space-y-2 border-l pl-4">
                              {list.length === 0 && <li className="text-sm text-muted-foreground">No companies yet.</li>}
                              {list.map((c) => (
                                <TreeCompany key={c.id} c={c} shared={c.types.length > 1} onLocations={d.canEdit ? () => setLocationsOf(c) : undefined} />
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
            <p className="text-sm text-muted-foreground">Companies without a type of business:</p>
            <ul className="space-y-2">
              {untyped.map((c) => (
                <TreeCompany key={c.id} c={c} shared={false} onLocations={d.canEdit ? () => setLocationsOf(c) : undefined} />
              ))}
            </ul>
          </div>
        )}
      </CardBody>
      {locationsOf && <LocationsDialog d={d} company={locationsOf} onClose={() => setLocationsOf(null)} />}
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

function TreeCompany({ c, shared, onLocations }: { c: GroupCompany; shared: boolean; onLocations?: () => void }) {
  return (
    <li className="rounded-lg border px-3 py-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <Building2 className="size-4 text-muted-foreground" />
          <span className={cn("text-sm font-medium", c.status === "inactive" && "text-muted-foreground")}>{c.shortName}</span>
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
        {c.locations.length === 0 && <li className="text-[0.8125rem] text-muted-foreground">No locations yet.</li>}
        {c.locations.map((l) => (
          <li key={l.id}>
            <Badge tone={!l.isActive ? "outline" : l.kind === "head_office" ? "primary" : "neutral"}>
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
function LocationsDialog({ d, company, onClose }: { d: GroupSetup; company: GroupCompany; onClose: () => void }) {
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
                <li key={b.id} className={cn("flex items-start justify-between gap-3 px-3 py-2", !b.isActive && "text-muted-foreground")}>
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2 text-sm">
                      <span className="font-medium">{b.name}</span>
                      <code className="text-[0.75rem] text-muted-foreground">{b.code}</code>
                      <Badge tone={b.kind === "head_office" ? "primary" : "neutral"}>{BRANCH_KIND_LABEL[b.kind]}</Badge>
                      {!b.isActive && <Badge tone="outline">Closed</Badge>}
                    </div>
                    <div className="text-[0.8125rem] text-muted-foreground">
                      {[b.address.line1, b.address.city, b.address.state].filter(Boolean).join(", ") || "No address yet"}
                    </div>
                    <div className="mt-1">
                      <BranchTypes names={b.types.map((t) => t.name)} />
                    </div>
                    {b.sharedWith.length > 0 && <div className="text-[0.75rem] text-muted-foreground">Also used by {b.sharedWith.join(", ")}</div>}
                  </div>
                  {data.canEdit && (
                    <Button variant="ghost" size="icon-sm" aria-label={`Edit ${b.name}`} onClick={() => setEditing(b)}>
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
          onClose={() => setEditing(null)}
        />
      )}
      {choosing && <CompanyBranchesDialog d={d} company={company} onClose={() => setChoosing(false)} />}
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
    mutationFn: ({ c, to }: { c: GroupCompany; to: "active" | "inactive" }) => call(`group/companies/${c.id}/status`, "PUT", { status: to }),
    onSuccess: (_, { c, to }) => {
      toast.success(to === "active" ? `${c.shortName} reopened.` : `${c.shortName} closed.`);
      refresh(true);
      setClosing(null);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const name = (code: string) => d.modules.find((m) => m.code === code)?.name ?? code;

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
              <TR key={c.id} className={cn(c.status === "inactive" && "text-muted-foreground")}>
                <TD>
                  <div className="font-medium">
                    {c.shortName}
                    {c.id === d.current && <span className="text-[0.75rem] font-normal text-muted-foreground"> · open now</span>}
                  </div>
                  <div className="text-[0.75rem] text-muted-foreground">
                    <code>{c.code}</code> · {c.legalName}
                  </div>
                </TD>
                <TD>
                  <div className="flex flex-wrap gap-1">
                    {c.types.map((t) => (
                      <Badge key={t.id} tone={t.primary ? "primary" : "neutral"}>
                        {t.name}
                      </Badge>
                    ))}
                  </div>
                </TD>
                <TD className="max-w-64 text-[0.8125rem]">{c.modules.map(name).join(", ")}</TD>
                <TD className="text-right tabular-nums">{c.branches}</TD>
                <TD>
                  <Badge tone={c.status === "active" ? "success" : "outline"}>{c.status === "active" ? "Open" : "Closed"}</Badge>
                </TD>
                <TD>
                  {d.canEdit && (
                    <div className="flex justify-end gap-1">
                      <Button variant="ghost" size="sm" onClick={() => setTypesOf(c)}>
                        Types
                      </Button>
                      <Button variant="ghost" size="sm" onClick={() => setLocationsOf(c)}>
                        Locations
                      </Button>
                      {c.status === "active" ? (
                        c.id !== d.current && (
                          <Button variant="ghost" size="sm" onClick={() => setClosing(c)}>
                            Close
                          </Button>
                        )
                      ) : (
                        <Button variant="ghost" size="sm" disabled={status.isPending} onClick={() => status.mutate({ c, to: "active" })}>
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
        Locations (head office, branches, plants, warehouses, stores) can be added and changed here for any company. Users and the rest of a
        company&apos;s settings are managed after switching to that company. A new company gets a head office; its chart of accounts and document
        numbering start the first time they are used.
      </p>
      {adding && <CompanyDialog d={d} onClose={() => setAdding(false)} />}
      {typesOf && <TypesDialog d={d} company={typesOf} onClose={() => setTypesOf(null)} />}
      {locationsOf && <LocationsDialog d={d} company={locationsOf} onClose={() => setLocationsOf(null)} />}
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
          A closed company keeps all its records but no one can open it until it is reopened.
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
      <p className="text-[0.8125rem] text-muted-foreground">They decide the company&apos;s modules. Mark one as the main type.</p>
      {error && <p className="text-[0.8125rem] text-destructive">{error}</p>}
      <ul className="max-h-64 divide-y overflow-y-auto rounded-lg border">
        {types.map((t) => {
          const on = ids.includes(t.id);
          return (
            <li key={t.id} className="flex items-center justify-between gap-3 px-3 py-2">
              <div className="flex items-center gap-3">
                <Checkbox
                  id={`type-${t.id}`}
                  checked={on}
                  onCheckedChange={(v) => {
                    const next = v === true ? [...ids, t.id] : ids.filter((x) => x !== t.id);
                    onChange(next, next.includes(primary) ? primary : (next[0] ?? ""));
                  }}
                />
                <label htmlFor={`type-${t.id}`} className="text-sm">
                  {t.name}
                  <span className="block text-[0.75rem] text-muted-foreground">{t.path}</span>
                </label>
              </div>
              {on && (
                <label className="flex items-center gap-1.5 text-[0.8125rem]">
                  <input type="radio" name="primary-type" checked={primary === t.id} onChange={() => onChange(ids, t.id)} />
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

function CompanyDialog({ d, onClose }: { d: GroupSetup; onClose: () => void }) {
  const { call, refresh } = useAdminCall();
  const [code, setCode] = useState("");
  const [shortName, setShortName] = useState("");
  const [legalName, setLegalName] = useState("");
  const [taxId, setTaxId] = useState("");
  const [fy, setFy] = useState(4);
  const [ids, setIds] = useState<string[]>([]);
  const [primary, setPrimary] = useState("");
  const [hoLocation, setHoLocation] = useState("");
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
        headOffice: hoLocation ? { locationId: hoLocation } : { code: hoCode, name: hoName, city: hoCity, state: hoState },
      }),
    onSuccess: () => {
      toast.success(`${shortName} added. Switch to it from the company menu to add branches and users.`);
      refresh(true); // the company switcher lists it now
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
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
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <div className="grid gap-4 sm:grid-cols-[8rem_minmax(0,1fr)]">
          <Field label="Code" htmlFor="co-code" error={errors.code} hint="e.g. SPJO">
            <Input
              id="co-code"
              className="font-mono uppercase"
              required
              maxLength={10}
              value={code}
              aria-invalid={!!errors.code}
              onChange={(e) => setCode(e.target.value.toUpperCase())}
            />
          </Field>
          <Field label="Short name" htmlFor="co-short" error={errors.shortName}>
            <Input id="co-short" required autoFocus maxLength={40} value={shortName} aria-invalid={!!errors.shortName} onChange={(e) => setShortName(e.target.value)} />
          </Field>
        </div>
        <Field label="Legal name" htmlFor="co-legal" error={errors.legalName}>
          <Input id="co-legal" required maxLength={160} value={legalName} aria-invalid={!!errors.legalName} onChange={(e) => setLegalName(e.target.value)} />
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="GSTIN / tax ID" htmlFor="co-tax" error={errors.taxId} hint="Optional">
            <Input id="co-tax" className="font-mono uppercase" maxLength={20} value={taxId} onChange={(e) => setTaxId(e.target.value.toUpperCase())} />
          </Field>
          <Field label="Financial year starts in" htmlFor="co-fy" error={errors.fiscalYearStart}>
            <Select id="co-fy" value={fy} onChange={(e) => setFy(Number(e.target.value))}>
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
        <Field label="Head office" htmlFor="co-ho-at" error={errors["headOffice.locationId"]} hint="Pick a branch the group already has, or make a new one.">
          <Select id="co-ho-at" value={hoLocation} onChange={(e) => setHoLocation(e.target.value)}>
            <option value="">New branch</option>
            {d.locations.map((l) => (
              <option key={l.id} value={l.id}>
                {l.name} ({l.code}){place(l.address) ? `, ${place(l.address)}` : ""}
              </option>
            ))}
          </Select>
        </Field>
        {!hoLocation && (
          <>
            <div className="grid gap-4 sm:grid-cols-[8rem_minmax(0,1fr)]">
              <Field label="Branch code" htmlFor="co-ho-code" error={errors["headOffice.code"]} hint="e.g. RNC">
                <Input
                  id="co-ho-code"
                  className="font-mono uppercase"
                  required
                  maxLength={10}
                  value={hoCode}
                  aria-invalid={!!errors["headOffice.code"]}
                  onChange={(e) => setHoCode(e.target.value.toUpperCase())}
                />
              </Field>
              <Field label="Head office name" htmlFor="co-ho" error={errors["headOffice.name"]}>
                <Input id="co-ho" required maxLength={80} value={hoName} onChange={(e) => setHoName(e.target.value)} />
              </Field>
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="City" htmlFor="co-city">
                <Input id="co-city" maxLength={120} value={hoCity} onChange={(e) => setHoCity(e.target.value)} />
              </Field>
              <Field label="State" htmlFor="co-state" error={errors["headOffice.state"]} hint="GST depends on it.">
                <Select id="co-state" value={hoState} onChange={(e) => setHoState(e.target.value)}>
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

function TypesDialog({ d, company, onClose }: { d: GroupSetup; company: GroupCompany; onClose: () => void }) {
  const { call, refresh } = useAdminCall();
  const [ids, setIds] = useState(company.types.map((t) => t.id));
  const [primary, setPrimary] = useState(company.types.find((t) => t.primary)?.id ?? "");
  const save = useMutation({
    mutationFn: () => call(`group/companies/${company.id}/types`, "PUT", { typeIds: ids, primaryTypeId: primary || null }),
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

const noAddress: Address = { line1: "", line2: "", city: "", state: "", postalCode: "" };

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
        <p className="text-[0.8125rem] text-muted-foreground">Nothing to choose yet.</p>
      ) : (
        <ul className="max-h-72 divide-y overflow-y-auto rounded-lg border">
          {items.map((it) => (
            <li key={it.id} className="flex items-center gap-3 px-3 py-2">
              <Checkbox
                id={`tick-${it.id}`}
                checked={ids.includes(it.id)}
                disabled={it.locked}
                onCheckedChange={(v) => onChange(v === true ? [...ids, it.id] : ids.filter((x) => x !== it.id))}
              />
              <label htmlFor={`tick-${it.id}`} className="text-sm">
                {it.label}
                {it.detail && <span className="block text-[0.75rem] text-muted-foreground">{it.detail}</span>}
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

/** Branches kept once for the whole group, and the companies that work at each. */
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
                      <code className="text-[0.75rem] text-muted-foreground">{l.code}</code>
                    </TD>
                    <TD className="text-[0.8125rem]">{place(l.address) || "—"}</TD>
                    <TD>
                      <div className="flex flex-wrap gap-1">
                        {open.length === 0 && <span className="text-[0.8125rem] text-muted-foreground">No company yet</span>}
                        {open.map((c) => (
                          <Badge key={c.companyId} tone={c.kind === "head_office" ? "primary" : "neutral"}>
                            {c.shortName} · {BRANCH_KIND_LABEL[c.kind]}
                            {c.types.length > 0 && ` · ${c.types.join(", ")}`}
                          </Badge>
                        ))}
                      </div>
                    </TD>
                    <TD>
                      {d.canEdit && (
                        <div className="flex justify-end gap-1">
                          <Button variant="ghost" size="sm" onClick={() => setCompaniesOf(l)}>
                            Companies
                          </Button>
                          <Button variant="ghost" size="icon-sm" aria-label={`Edit ${l.name}`} onClick={() => setEditing(l)}>
                            <Pencil className="text-muted-foreground" />
                          </Button>
                          {l.companies.length === 0 && (
                            <Button variant="ghost" size="icon-sm" aria-label={`Delete ${l.name}`} onClick={() => setDeleting(l)}>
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
        A branch is made once for the group and can be used by several companies. Each company keeps its own stock, bill numbers, GSTIN and
        accounts there. Taking a company off a branch closes that company&apos;s branch; its records stay.
      </p>
      {editing && <GroupBranchDialog d={d} location={editing === "new" ? null : editing} onClose={() => setEditing(null)} />}
      {companiesOf && <BranchCompaniesDialog d={d} location={companiesOf} onClose={() => setCompaniesOf(null)} />}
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
          No company has used this branch, so it can be removed.
        </ConfirmDialog>
      )}
    </div>
  );
}

/** Adds a group branch, or changes its code, name and address for every company that uses it. */
function GroupBranchDialog({ d, location, onClose }: { d: GroupSetup; location: GroupLocation | null; onClose: () => void }) {
  const { call, refresh } = useAdminCall();
  const [code, setCode] = useState(location?.code ?? "");
  const [name, setName] = useState(location?.name ?? "");
  const [address, setAddress] = useState<Address>({ ...noAddress, ...location?.address });
  const [ids, setIds] = useState<string[]>([]);
  const save = useMutation({
    mutationFn: () =>
      location
        ? call(`group/locations/${location.id}`, "PUT", { code, name, address })
        : call("group/locations", "POST", { code, name, address, companyIds: ids }),
    onSuccess: () => {
      toast.success(location ? `${name} saved.` : `${name} added.`);
      refresh(true);
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["code", "name", "companyIds", "address.line1", "address.line2", "address.city", "address.state", "address.postalCode"]);
  const addr = (k: keyof Address) => (e: React.ChangeEvent<HTMLInputElement>) => setAddress((a) => ({ ...a, [k]: e.target.value }));
  const users = location?.companies.filter((c) => c.isActive).map((c) => c.shortName) ?? [];
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={location ? `Edit ${location.name}` : "Add a branch"}
      description={location ? undefined : `It is kept once for ${d.group.name}. Tick the companies that work here.`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="group-branch-form" type="submit" loading={save.isPending}>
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
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        {users.length > 1 && <Alert tone="info">This changes the branch for {users.join(", ")}.</Alert>}
        <div className="grid gap-4 sm:grid-cols-[8rem_minmax(0,1fr)]">
          <Field label="Code" htmlFor="gb-code" error={errors.code} hint="e.g. PLM">
            <Input
              id="gb-code"
              className="font-mono uppercase"
              required
              maxLength={10}
              value={code}
              aria-invalid={!!errors.code}
              onChange={(e) => setCode(e.target.value.toUpperCase())}
            />
          </Field>
          <Field label="Name" htmlFor="gb-name" error={errors.name}>
            <Input id="gb-name" required autoFocus maxLength={80} value={name} aria-invalid={!!errors.name} onChange={(e) => setName(e.target.value)} />
          </Field>
        </div>
        <Field label="Address" htmlFor="gb-line1" error={errors["address.line1"]}>
          <Input id="gb-line1" placeholder="Street and number" value={address.line1} onChange={addr("line1")} />
        </Field>
        <Input aria-label="Address line 2" placeholder="Area or landmark (optional)" value={address.line2} onChange={addr("line2")} />
        <div className="grid gap-4 sm:grid-cols-3">
          <Field label="City" htmlFor="gb-city" error={errors["address.city"]}>
            <Input id="gb-city" value={address.city} onChange={addr("city")} />
          </Field>
          <Field label="State" htmlFor="gb-state" error={errors["address.state"]} hint="GST depends on it.">
            <Select id="gb-state" value={address.state} onChange={(e) => setAddress((a) => ({ ...a, state: e.target.value }))}>
              <option value="">Choose…</option>
              {address.state && !STATES.some((s) => s.name === address.state) && <option value={address.state}>{address.state}</option>}
              {STATES.filter((s) => s.code !== "96").map((s) => (
                <option key={s.code} value={s.name}>
                  {s.name}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="PIN code" htmlFor="gb-pin" error={errors["address.postalCode"]}>
            <Input id="gb-pin" inputMode="numeric" value={address.postalCode} onChange={addr("postalCode")} />
          </Field>
        </div>
        {!location && (
          <TickList
            legend="Companies at this branch"
            items={d.companies.filter((c) => c.status === "active").map((c) => ({ id: c.id, label: c.shortName, detail: c.code }))}
            ids={ids}
            onChange={setIds}
            error={errors.companyIds}
          />
        )}
      </form>
    </FormDialog>
  );
}

/** Which companies work at a group branch. */
function BranchCompaniesDialog({ d, location, onClose }: { d: GroupSetup; location: GroupLocation; onClose: () => void }) {
  const { call, refresh } = useAdminCall();
  const [ids, setIds] = useState(location.companies.filter((c) => c.isActive).map((c) => c.companyId));
  const save = useMutation({
    mutationFn: () => call(`group/locations/${location.id}/companies`, "PUT", { companyIds: ids }),
    onSuccess: () => {
      toast.success(`Companies at ${location.name} saved.`);
      refresh(true);
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["companyIds"]);
  const headOf = new Set(location.companies.filter((c) => c.kind === "head_office" && c.isActive).map((c) => c.companyId));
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
          <Button onClick={() => save.mutate()} loading={save.isPending}>
            Save companies
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        {general && <Alert tone="error">{general}</Alert>}
        <TickList
          legend="Companies"
          hint="A company taken off keeps its records here, and can be ticked again later. A head office cannot be taken off."
          items={d.companies
            .filter((c) => c.status === "active" || ids.includes(c.id))
            .map((c) => ({ id: c.id, label: c.shortName, detail: headOf.has(c.id) ? "Head office here" : c.code, locked: headOf.has(c.id) }))}
          ids={ids}
          onChange={setIds}
          error={errors.companyIds}
        />
      </div>
    </FormDialog>
  );
}

/** Which group branches a company works at. */
function CompanyBranchesDialog({ d, company, onClose }: { d: GroupSetup; company: GroupCompany; onClose: () => void }) {
  const { call, refresh } = useAdminCall();
  const mine = (l: GroupLocation) => l.companies.find((c) => c.companyId === company.id);
  const [ids, setIds] = useState(d.locations.filter((l) => mine(l)?.isActive).map((l) => l.id));
  const save = useMutation({
    mutationFn: () => call(`group/companies/${company.id}/locations`, "PUT", { locationIds: ids }),
    onSuccess: () => {
      toast.success(`Branches of ${company.shortName} saved.`);
      refresh(true);
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["locationIds"]);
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
          <Button onClick={() => save.mutate()} loading={save.isPending}>
            Save branches
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        {general && <Alert tone="error">{general}</Alert>}
        <TickList
          legend="Group branches"
          hint="A ticked branch opens for this company with its own stock and bill numbers. Taking one off closes it for this company; its records stay."
          items={d.locations.map((l) => {
            const m = mine(l);
            const others = l.companies.filter((c) => c.companyId !== company.id && c.isActive).map((c) => c.shortName);
            const head = m?.kind === "head_office" && m.isActive;
            return {
              id: l.id,
              label: `${l.name} (${l.code})`,
              detail: [head ? "Head office" : "", place(l.address), others.length ? `Also ${others.join(", ")}` : ""].filter(Boolean).join(" · "),
              locked: head,
            };
          })}
          ids={ids}
          onChange={setIds}
          error={errors.locationIds}
        />
      </div>
    </FormDialog>
  );
}
