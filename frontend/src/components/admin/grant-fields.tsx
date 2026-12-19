"use client";

import { LEVEL_NAME, targetKey, type GrantOptions, type Level, type RoleScope } from "@/lib/admin";
import { Field, Input } from "@/components/ui/form";
import { Select } from "@/components/ui/controls";
import { Alert } from "@/components/ui/display";
import { today } from "./shared";

export type GrantValue = { roleId: string; target: string; validTo: string; types: string[]; allTypes: boolean };

export const emptyGrant: GrantValue = { roleId: "", target: "", validTo: "", types: [], allTypes: false };

function acceptsTypes(target: string) {
  return target.startsWith("branch:") || target.startsWith("company:");
}

export function grantComplete(v: GrantValue) {
  return Boolean(v.target && v.roleId && (!acceptsTypes(v.target) || (v.allTypes ? !v.types.length : v.types.length > 0)));
}

/** The body of a grant request: role, the level and node it applies at, and an optional end date. */
export function grantBody(v: GrantValue) {
  const [level, targetId] = v.target.split(":") as [Level, string];
  if (!grantComplete(v)) throw new Error("Select the role, place and business scope.");
  const scope = acceptsTypes(v.target) ? { types: v.types, allTypes: v.allTypes } : {};
  return { roleId: v.roleId, level, targetId, validTo: v.validTo || undefined, ...scope };
}

const SCOPE_GROUP: Record<RoleScope, string> = {
  template: "Standard roles",
  group: "Group roles",
  company: "Roles of this company",
};

const LEVELS: Level[] = ["group", "category", "subCategory", "type", "company", "branch"];

/**
 * Role, where it applies and until when. Only places the signed-in admin administers are offered,
 * and for each role only the places where they hold every permission it includes.
 */
export function GrantFields({
  options,
  value,
  onChange,
  errors,
  idPrefix,
}: {
  options: GrantOptions;
  value: GrantValue;
  onChange: (v: GrantValue) => void;
  errors: Record<string, string>;
  idPrefix: string;
}) {
  const role = options.roles.find((r) => r.id === value.roleId);
  const allowed = new Set(role?.allowedAt ?? []);
  const targets = options.targets.filter((t) => allowed.has(targetKey(t)));
  const grantableRoles = options.roles.filter((r) => r.allowedAt.length > 0);

  if (grantableRoles.length === 0) {
    return (
      <Alert tone="info" title="Nothing you can grant here">
        You can only give roles whose permissions you hold yourself, at places you administer.
      </Alert>
    );
  }

  return (
    <div className="space-y-4">
      <Field label="Role" htmlFor={`${idPrefix}-role`} error={errors.roleId} hint={role?.description || undefined}>
        <Select
          id={`${idPrefix}-role`}
          value={value.roleId}
          aria-invalid={!!errors.roleId}
          onChange={(e) => {
            const next = options.roles.find((r) => r.id === e.target.value);
            // Keep the place when the new role can be given there too; otherwise pick the first allowed one.
            const keep = next?.allowedAt.includes(value.target) ? value.target : (next?.allowedAt.find((k) => k.startsWith("company:")) ?? next?.allowedAt[0] ?? "");
            onChange({ ...value, roleId: e.target.value, target: keep, types: [], allTypes: false });
          }}
        >
          <option value="">Choose a role…</option>
          {(["template", "group", "company"] as RoleScope[]).map((scope) => {
            const list = grantableRoles.filter((r) => r.scope === scope);
            return list.length === 0 ? null : (
              <optgroup key={scope} label={SCOPE_GROUP[scope]}>
                {list.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.name}
                  </option>
                ))}
              </optgroup>
            );
          })}
        </Select>
      </Field>

      <Field
        label="Applies to"
        htmlFor={`${idPrefix}-target`}
        error={errors.targetId || errors.level}
        hint="A grant higher up reaches every company and branch below it."
      >
        <Select
          id={`${idPrefix}-target`}
          value={value.target}
          disabled={!role}
          aria-invalid={!!(errors.targetId || errors.level)}
          onChange={(e) => onChange({ ...value, target: e.target.value, types: [], allTypes: false })}
        >
          {!role && <option value="">Choose a role first</option>}
          {LEVELS.map((level) => {
            const list = targets.filter((t) => t.level === level);
            return list.length === 0 ? null : (
              <optgroup key={level} label={LEVEL_NAME[level]}>
                {list.map((t) => (
                  <option key={targetKey(t)} value={targetKey(t)}>
                    {t.path && level !== "company" && level !== "branch" ? `${t.name} (${t.path})` : t.name}
                  </option>
                ))}
              </optgroup>
            );
          })}
        </Select>
      </Field>

      {acceptsTypes(value.target) && (
        <fieldset className="space-y-2 rounded-md border p-3 text-sm">
          <legend className="px-1 font-medium">Business access</legend>
          <p className="text-muted-foreground">Choose the types allowed at this place. Selected types only apply at matching branches. All types also covers setup rights in the role.</p>
          <label className="flex items-center gap-2">
            <input type="checkbox" checked={value.allTypes} onChange={e => onChange({...value, allTypes: e.target.checked, types: []})} />
            All types
          </label>
          {options.businessTypes?.map(t => (
            <label key={t.id} className="flex items-center gap-2">
              <input type="checkbox" disabled={value.allTypes} checked={value.types.includes(t.id)}
                onChange={e => onChange({...value, types: e.target.checked ? [...value.types,t.id] : value.types.filter(id => id !== t.id)})} />
              {t.name} {t.path && " · " + t.path}
            </label>
          ))}
          {errors.types && <p role="alert">{errors.types}</p>}
        </fieldset>
      )}

      <Field label="Valid until (optional)" htmlFor={`${idPrefix}-until`} error={errors.validTo} hint="Leave empty for access that does not end.">
        <Input
          id={`${idPrefix}-until`}
          type="date"
          min={today()}
          value={value.validTo}
          aria-invalid={!!errors.validTo}
          onChange={(e) => onChange({ ...value, validTo: e.target.value })}
        />
      </Field>
    </div>
  );
}
