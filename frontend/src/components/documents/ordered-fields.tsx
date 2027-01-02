"use client";

import { Fragment, type ReactNode } from "react";
import { formFields, rendererOf, type FieldDef, type FieldOpts } from "@/lib/fields";

/** Renders form fields in the shared definition order. Required fields stay even if a layout drops them. */
export function OrderedFields({
  defs,
  render,
  opts,
  wrapGroup,
  only,
}: {
  defs: readonly FieldDef[];
  render: Record<string, () => ReactNode>;
  opts?: FieldOpts;
  wrapGroup?: (group: string, children: ReactNode) => ReactNode;
  only?: readonly string[];
}) {
  const fields = formFields(defs, opts).filter((f) => !only || only.includes(f.key));
  const nodes: ReactNode[] = [];
  let i = 0;
  while (i < fields.length) {
    const field = fields[i]!;
    const group = field.group;
    if (!group || !wrapGroup) {
      nodes.push(<Fragment key={field.key}>{rendererOf(field.key, render)()}</Fragment>);
      i += 1;
      continue;
    }
    const chunk: FieldDef[] = [];
    while (i < fields.length && fields[i]!.group === group) {
      chunk.push(fields[i]!);
      i += 1;
    }
    nodes.push(
      <Fragment key={`${group}:${chunk.map((f) => f.key).join(",")}`}>
        {wrapGroup(
          group,
          chunk.map((f) => (
            <Fragment key={f.key}>{rendererOf(f.key, render)()}</Fragment>
          )),
        )}
      </Fragment>,
    );
  }
  return nodes;
}

export function formGroups(defs: readonly FieldDef[], opts?: FieldOpts, only?: readonly string[]): { group: string; keys: string[] }[] {
  const fields = formFields(defs, opts).filter((f) => !only || only.includes(f.key));
  const groups: { group: string; keys: string[] }[] = [];
  for (const field of fields) {
    const group = field.group ?? field.key;
    const last = groups[groups.length - 1];
    if (last && last.group === group) last.keys.push(field.key);
    else groups.push({ group, keys: [field.key] });
  }
  return groups;
}
