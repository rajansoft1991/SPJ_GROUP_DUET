"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { FolderTree, Pencil, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { useAdminCall, type GroupCategory, type GroupModule, type GroupSetup, type GroupSubCategory, type NodeLevel } from "@/lib/admin";
import { errorMessage } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Checkbox, ConfirmDialog, EmptyState, FormDialog, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { CODE_LOCKED, codeHint, useCodeCheck } from "@/lib/codes";
import { fieldErrors, formError } from "./shared";
import { GroupPage } from "./group";

const LEVEL_WORD: Record<NodeLevel, string> = { category: "business category", subCategory: "sub-category", type: "type of business" };

/** A sub-category's resulting list: the category's list with its own changes. */
function subList(cat: GroupCategory, sub: GroupSubCategory, modules: GroupModule[]) {
  return modules.filter((m) => sub.modules[m.code] ?? cat.modules.includes(m.code)).map((m) => m.code);
}

function moduleName(d: GroupSetup) {
  return (code: string) => d.modules.find((m) => m.code === code)?.name ?? code;
}

function Changes({ changes, name }: { changes: Record<string, boolean>; name: (c: string) => string }) {
  const add = Object.keys(changes).filter((c) => changes[c]);
  const remove = Object.keys(changes).filter((c) => !changes[c]);
  if (add.length === 0 && remove.length === 0) return <span className="text-muted-foreground">Same as above</span>;
  return (
    <span>
      {add.length > 0 && <>Adds {add.map(name).join(", ")}</>}
      {add.length > 0 && remove.length > 0 && <>; </>}
      {remove.length > 0 && <>Removes {remove.map(name).join(", ")}</>}
    </span>
  );
}

/** One row's edit and delete buttons. */
function RowActions({ name, onEdit, onDelete }: { name: string; onEdit: () => void; onDelete: () => void }) {
  return (
    <div className="flex justify-end gap-1">
      <Button variant="ghost" size="icon-sm" aria-label={`Edit ${name}`} onClick={onEdit}>
        <Pencil className="text-muted-foreground" />
      </Button>
      <Button variant="ghost" size="icon-sm" aria-label={`Delete ${name}`} onClick={onDelete}>
        <Trash2 className="text-muted-foreground" />
      </Button>
    </div>
  );
}

/** A filter over the business categories. */
function CategoryFilter({ d, value, onChange }: { d: GroupSetup; value: string; onChange: (v: string) => void }) {
  return (
    <div className="w-64">
      <Select aria-label="Business category" value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">All business categories</option>
        {d.categories.map((c) => (
          <option key={c.id} value={c.id}>
            {c.name}
          </option>
        ))}
      </Select>
    </div>
  );
}

type Editing = { level: NodeLevel; id?: string } | null;
type Deleting = { level: NodeLevel; id: string; name: string } | null;

// ---------- Business categories ----------

export function CategoriesView() {
  return (
    <GroupPage title="Business Category" description="The top level of the group, such as Trading, Manufacturing or Services. Each has its default modules.">
      {(d) => <CategoriesList d={d} />}
    </GroupPage>
  );
}

function CategoriesList({ d }: { d: GroupSetup }) {
  const [editing, setEditing] = useState<Editing>(null);
  const [deleting, setDeleting] = useState<Deleting>(null);
  const name = moduleName(d);
  return (
    <div className="space-y-4">
      {d.canEdit && (
        <div className="flex justify-end">
          <Button onClick={() => setEditing({ level: "category" })}>
            <Plus />
            Add business category
          </Button>
        </div>
      )}
      <Card className="overflow-hidden">
        {d.categories.length === 0 ? (
          <EmptyState icon={<FolderTree />} title="No business categories yet" />
        ) : (
          <Table>
            <THead>
              <tr>
                <TH>Business category</TH>
                <TH className="text-right">Sub-categories</TH>
                <TH>Default modules</TH>
                <TH className="w-24">
                  <span className="sr-only">Actions</span>
                </TH>
              </tr>
            </THead>
            <tbody>
              {d.categories.map((c) => (
                <TR key={c.id}>
                  <TD>
                    <div className="font-medium">{c.name}</div>
                    <code className="text-[0.75rem] text-muted-foreground">{c.code}</code>
                  </TD>
                  <TD className="text-right tabular-nums">{c.subCategories.length}</TD>
                  <TD className="max-w-96 text-[0.8125rem]">{c.modules.map(name).join(", ") || "None"}</TD>
                  <TD>
                    {d.canEdit && (
                      <RowActions
                        name={c.name}
                        onEdit={() => setEditing({ level: "category", id: c.id })}
                        onDelete={() => setDeleting({ level: "category", id: c.id, name: c.name })}
                      />
                    )}
                  </TD>
                </TR>
              ))}
            </tbody>
          </Table>
        )}
      </Card>
      {editing && <NodeForm d={d} edit={editing} onClose={() => setEditing(null)} />}
      {deleting && <DeleteNode node={deleting} onClose={() => setDeleting(null)} />}
    </div>
  );
}

// ---------- Sub-categories ----------

export function SubCategoriesView() {
  return (
    <GroupPage title="Business Sub-Category" description="The second level, inside a business category, such as Fertilizer or Petroleum under Trading.">
      {(d) => <SubCategoriesList d={d} />}
    </GroupPage>
  );
}

function SubCategoriesList({ d }: { d: GroupSetup }) {
  const [filter, setFilter] = useState("");
  const [editing, setEditing] = useState<Editing>(null);
  const [deleting, setDeleting] = useState<Deleting>(null);
  const name = moduleName(d);
  const rows = d.categories.filter((c) => !filter || c.id === filter).flatMap((c) => c.subCategories.map((s) => ({ cat: c, sub: s })));
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <CategoryFilter d={d} value={filter} onChange={setFilter} />
        {d.canEdit && (
          <Button onClick={() => setEditing({ level: "subCategory" })} disabled={d.categories.length === 0}>
            <Plus />
            Add sub-category
          </Button>
        )}
      </div>
      <Card className="overflow-hidden">
        {rows.length === 0 ? (
          <EmptyState icon={<FolderTree />} title={d.categories.length === 0 ? "Add a business category first" : "No sub-categories yet"} />
        ) : (
          <Table>
            <THead>
              <tr>
                <TH>Sub-category</TH>
                <TH>Business category</TH>
                <TH className="text-right">Types of business</TH>
                <TH>Modules</TH>
                <TH className="w-24">
                  <span className="sr-only">Actions</span>
                </TH>
              </tr>
            </THead>
            <tbody>
              {rows.map(({ cat, sub }) => (
                <TR key={sub.id}>
                  <TD>
                    <div className="font-medium">{sub.name}</div>
                    <code className="text-[0.75rem] text-muted-foreground">{sub.code}</code>
                  </TD>
                  <TD className="text-[0.8125rem]">{cat.name}</TD>
                  <TD className="text-right tabular-nums">{sub.types.length}</TD>
                  <TD className="max-w-96 text-[0.8125rem]">
                    <Changes changes={sub.modules} name={name} />
                  </TD>
                  <TD>
                    {d.canEdit && (
                      <RowActions
                        name={sub.name}
                        onEdit={() => setEditing({ level: "subCategory", id: sub.id })}
                        onDelete={() => setDeleting({ level: "subCategory", id: sub.id, name: sub.name })}
                      />
                    )}
                  </TD>
                </TR>
              ))}
            </tbody>
          </Table>
        )}
      </Card>
      {editing && <NodeForm d={d} edit={editing} onClose={() => setEditing(null)} />}
      {deleting && <DeleteNode node={deleting} onClose={() => setDeleting(null)} />}
    </div>
  );
}

// ---------- Types of business ----------

export function BusinessTypesView() {
  return (
    <GroupPage title="Type of Business" description="The third level, inside a sub-category, such as Fixed Pump or Wholesale. Companies are put under these.">
      {(d) => <TypesList d={d} />}
    </GroupPage>
  );
}

function TypesList({ d }: { d: GroupSetup }) {
  const [filter, setFilter] = useState("");
  const [editing, setEditing] = useState<Editing>(null);
  const [deleting, setDeleting] = useState<Deleting>(null);
  const name = moduleName(d);
  const rows = d.categories
    .filter((c) => !filter || c.id === filter)
    .flatMap((c) => c.subCategories.flatMap((s) => s.types.map((t) => ({ cat: c, sub: s, t }))));
  const hasSubs = d.categories.some((c) => c.subCategories.length > 0);
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <CategoryFilter d={d} value={filter} onChange={setFilter} />
        {d.canEdit && (
          <Button onClick={() => setEditing({ level: "type" })} disabled={!hasSubs}>
            <Plus />
            Add type of business
          </Button>
        )}
      </div>
      <Card className="overflow-hidden">
        {rows.length === 0 ? (
          <EmptyState icon={<FolderTree />} title={hasSubs ? "No types of business yet" : "Add a sub-category first"} />
        ) : (
          <Table>
            <THead>
              <tr>
                <TH>Type of business</TH>
                <TH>Belongs to</TH>
                <TH className="text-right">Companies</TH>
                <TH>Modules</TH>
                <TH className="w-24">
                  <span className="sr-only">Actions</span>
                </TH>
              </tr>
            </THead>
            <tbody>
              {rows.map(({ cat, sub, t }) => (
                <TR key={t.id}>
                  <TD>
                    <div className="font-medium">{t.name}</div>
                    <code className="text-[0.75rem] text-muted-foreground">{t.code}</code>
                  </TD>
                  <TD className="text-[0.8125rem]">
                    {cat.name} › {sub.name}
                  </TD>
                  <TD className="text-right">
                    <Badge tone={t.companies ? "primary" : "outline"}>{t.companies}</Badge>
                  </TD>
                  <TD className="max-w-96 text-[0.8125rem]">{t.enabled.map(name).join(", ") || "None"}</TD>
                  <TD>
                    {d.canEdit && (
                      <RowActions
                        name={t.name}
                        onEdit={() => setEditing({ level: "type", id: t.id })}
                        onDelete={() => setDeleting({ level: "type", id: t.id, name: t.name })}
                      />
                    )}
                  </TD>
                </TR>
              ))}
            </tbody>
          </Table>
        )}
      </Card>
      {editing && <NodeForm d={d} edit={editing} onClose={() => setEditing(null)} />}
      {deleting && <DeleteNode node={deleting} onClose={() => setDeleting(null)} />}
    </div>
  );
}

// ---------- One form for a category, sub-category or type: details and modules together ----------

type Choice = "follow" | "add" | "remove";
type Found = { id: string; code: string; name: string; sortOrder: number; parentId: string; modules: string[] | Record<string, boolean> };

function findNode(d: GroupSetup, level: NodeLevel, id?: string): Found | null {
  if (!id) return null;
  for (const c of d.categories) {
    if (level === "category" && c.id === id) return { ...c, parentId: "" };
    for (const s of c.subCategories) {
      if (level === "subCategory" && s.id === id) return { ...s, parentId: c.id };
      for (const t of s.types) if (level === "type" && t.id === id) return { ...t, parentId: s.id };
    }
  }
  return null;
}

/** What the level above gives: the category's list for a sub-category, the sub-category's resulting list for a type. */
function aboveOf(d: GroupSetup, level: NodeLevel, parentId: string): { list: string[]; name: string } | null {
  for (const c of d.categories) {
    if (level === "subCategory" && c.id === parentId) return { list: c.modules, name: c.name };
    for (const s of c.subCategories) if (level === "type" && s.id === parentId) return { list: subList(c, s, d.modules), name: s.name };
  }
  return null;
}

export function NodeForm({ d, edit, onClose }: { d: GroupSetup; edit: { level: NodeLevel; id?: string }; onClose: () => void }) {
  const { call, refresh } = useAdminCall();
  const node = findNode(d, edit.level, edit.id);
  const isCat = edit.level === "category";
  const word = LEVEL_WORD[edit.level];
  const [parentId, setParentId] = useState(node?.parentId ?? "");
  const [code, setCode] = useState(node?.code ?? "");
  const [name, setName] = useState(node?.name ?? "");
  const [sortOrder, setSortOrder] = useState(String(node?.sortOrder ?? 0));
  const [list, setList] = useState<Set<string>>(() => new Set(isCat && Array.isArray(node?.modules) ? node.modules : []));
  const [choice, setChoice] = useState<Record<string, Choice>>(() => {
    const out: Record<string, Choice> = {};
    const own = node && !Array.isArray(node.modules) ? node.modules : {};
    for (const m of d.modules) out[m.code] = own[m.code] === undefined ? "follow" : own[m.code] ? "add" : "remove";
    return out;
  });
  const above = isCat ? null : aboveOf(d, edit.level, parentId);

  const save = useMutation({
    mutationFn: async () => {
      let id = node?.id;
      if (node) {
        await call(`group/nodes/${edit.level}/${node.id}`, "PUT", { name, sortOrder: Number(sortOrder) || 0 });
      } else {
        const res = await call<{ id: string }>("group/nodes", "POST", {
          level: edit.level,
          parentId: isCat ? null : parentId || null,
          code,
          name,
          sortOrder: Number(sortOrder) || 0,
        });
        id = res.id;
      }
      const body: Record<string, boolean | null> = {};
      for (const m of d.modules) body[m.code] = isCat ? list.has(m.code) : choice[m.code] === "follow" ? null : choice[m.code] === "add";
      if (isCat) body.admin = true;
      await call(`group/nodes/${edit.level}/${id}/modules`, "PUT", { modules: body });
    },
    onSuccess: () => {
      toast.success(node ? `${name} saved.` : `${name} added.`);
      refresh(true); // menus change for the companies under it
      onClose();
    },
    onError: () => refresh(true), // a new node may exist even if its modules failed
  });
  const errors = fieldErrors(save.error);
  // A new code is checked as it is typed, inside its parent (CODE-LOCK-01); an existing one is locked.
  const codePath = node || (!isCat && !parentId) ? null : `group/code-available?level=${edit.level}${isCat ? "" : `&parentId=${parentId}`}`;
  const codeCheck = useCodeCheck(edit.level, code, codePath);
  const general = formError(save.error, ["code", "name", "sortOrder", "parentId"]);

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={node ? `Edit ${node.name}` : `Add a ${word}`}
      className="max-w-2xl"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="node-form" type="submit" loading={save.isPending}>
            {node ? "Save" : "Add"}
          </Button>
        </>
      }
    >
      <form
        id="node-form"
        className="space-y-5"
        onSubmit={(e) => {
          e.preventDefault();
          if (node || codeCheck.submit()) save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        {!isCat && (
          <Field
            label={edit.level === "subCategory" ? "Business category" : "Sub-category"}
            htmlFor="node-parent"
            error={errors.parentId}
            hint={node ? "Fixed once made." : undefined}
          >
            <Select id="node-parent" required disabled={!!node} value={parentId} onChange={(e) => setParentId(e.target.value)}>
              <option value="">Choose…</option>
              {edit.level === "subCategory"
                ? d.categories.map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.name}
                    </option>
                  ))
                : d.categories.map((c) =>
                    c.subCategories.length === 0 ? null : (
                      <optgroup key={c.id} label={c.name}>
                        {c.subCategories.map((s) => (
                          <option key={s.id} value={s.id}>
                            {s.name}
                          </option>
                        ))}
                      </optgroup>
                    ),
                  )}
            </Select>
          </Field>
        )}
        <div className="grid gap-4 sm:grid-cols-[12rem_minmax(0,1fr)_7rem]">
          <Field label="Code" htmlFor="node-code" error={node ? errors.code : codeCheck.error(errors.code)} hint={node ? CODE_LOCKED : `${codeHint(edit.level)} e.g. FIXED_PUMP`}>
            <Input
              id="node-code"
              className="font-mono uppercase"
              required
              readOnly={!!node}
              aria-readonly={!!node}
              value={code}
              aria-invalid={!!(node ? errors.code : codeCheck.error(errors.code))}
              onChange={(e) => !node && setCode(e.target.value)}
              onBlur={() => !node && codeCheck.flush()}
            />
          </Field>
          <Field label="Name" htmlFor="node-name" error={errors.name}>
            <Input id="node-name" required autoFocus maxLength={80} value={name} aria-invalid={!!errors.name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field label="Position" htmlFor="node-sort" error={errors.sortOrder}>
            <Input id="node-sort" type="number" min={0} max={9999} value={sortOrder} onChange={(e) => setSortOrder(e.target.value)} />
          </Field>
        </div>

        <fieldset className="space-y-2">
          <legend className="text-sm font-medium">Modules</legend>
          <p className="text-[0.8125rem] text-muted-foreground">
            {isCat
              ? "The default modules for every company under this category."
              : above
                ? `Follow ${above.name}, or switch a module on or off only here.`
                : "Choose where it belongs first."}{" "}
            A company can still switch a module on or off in its own settings.
          </p>
          <ul className="divide-y rounded-lg border">
            {d.modules.map((m) => {
              const locked = m.code === "admin";
              if (isCat) {
                return (
                  <li key={m.code} className="flex items-center gap-3 px-3 py-2">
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
              const inherited = above?.list.includes(m.code) ?? false;
              return (
                <li key={m.code} className="flex items-center justify-between gap-3 px-3 py-2">
                  <div className="min-w-0">
                    <label htmlFor={`mod-${m.code}`} className="text-sm font-medium">
                      {m.name}
                    </label>
                    {above && <p className="text-[0.75rem] text-muted-foreground">{inherited ? `On in ${above.name}` : `Off in ${above.name}`}</p>}
                  </div>
                  <Select
                    id={`mod-${m.code}`}
                    className="w-44"
                    disabled={locked}
                    value={choice[m.code]}
                    onChange={(e) => setChoice((c) => ({ ...c, [m.code]: e.target.value as Choice }))}
                  >
                    <option value="follow">Follow{above ? ` (${inherited ? "on" : "off"})` : ""}</option>
                    <option value="add">Always on here</option>
                    <option value="remove">Always off here</option>
                  </Select>
                </li>
              );
            })}
          </ul>
        </fieldset>
      </form>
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
      Only an empty {LEVEL_WORD[node.level]} can be deleted: nothing under it, no company using it, and no role or grant tied to it. It moves to the Recycle Bin, where it can be restored.
    </ConfirmDialog>
  );
}
