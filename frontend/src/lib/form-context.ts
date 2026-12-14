"use client";

/**
 * The branch and type of business of an entry form (invoice, bill, order), started from the
 * working context chosen in the top bar. Shared by the three forms so they follow one rule:
 *
 * - an existing document keeps its branch and type; one made from another document (an order, a
 *   goods receipt) cannot change its type at all
 * - a new entry starts at the working branch when the user may use it there, otherwise at the only
 *   branch available; with several and none chosen, the user picks (no silent first branch)
 * - the type is the working type when it is valid at the branch, otherwise the only type mapped
 *   at the branch; with several, the user picks. Only while the server's operational scope rule is
 *   off does an entry still fall back to the company's primary type, as it always did
 *
 * See docs/OPERATIONAL_VIEWS.md (context resolution).
 */
import { useState } from "react";
import { useCompany } from "@/components/shell/context";
import { typeLabel } from "./operational-context";

export type BusinessTypeOption = { id: string; name: string; subCategory: string; category: string; primary: boolean };

type BranchOption = { id: string; name: string; code: string; canCreate: boolean; canEdit: boolean; types: string[] };
type FormOptions = { branches: BranchOption[]; businessTypes: BusinessTypeOption[]; enforced: boolean };

/** The type choices at a branch: only its mapped types while the rule is on. */
export function typesAt(options: FormOptions, branchId: string): BusinessTypeOption[] {
  if (!options.enforced) return options.businessTypes;
  const mapped = new Set(options.branches.find((b) => b.id === branchId)?.types ?? []);
  return options.businessTypes.filter((t) => mapped.has(t.id));
}

function startType(options: FormOptions, branchId: string, wanted: string | null): string {
  const choices = typesAt(options, branchId);
  if (wanted && choices.some((t) => t.id === wanted)) return wanted;
  const mapped = options.branches.find((b) => b.id === branchId)?.types ?? [];
  const atBranch = choices.filter((t) => mapped.includes(t.id));
  if (atBranch.length === 1) return atBranch[0].id;
  if (options.enforced) return "";
  return options.businessTypes.find((t) => t.primary)?.id ?? ""; // legacy, rule off
}

export function useEntryContext(
  options: FormOptions,
  doc?: { branch: { id: string }; businessType: { id: string }; linked: boolean },
) {
  const { branchId: workingBranch, typeId: workingType } = useCompany();
  const branches = options.branches.filter((b) => (doc ? b.canEdit : b.canCreate));
  const [branchId, setBranch] = useState(
    () => doc?.branch.id ?? branches.find((b) => b.id === workingBranch)?.id ?? (branches.length === 1 ? branches[0].id : ""),
  );
  const [typeId, setTypeId] = useState(() => doc?.businessType.id ?? (branchId ? startType(options, branchId, workingType) : ""));

  const setBranchId = (id: string) => {
    setBranch(id);
    // Keep the type when it is still valid at the new branch; never move a linked document's type.
    if (doc?.linked) return;
    setTypeId((t) => (typesAt(options, id).some((x) => x.id === t) ? t : startType(options, id, workingType)));
  };

  const choices = branchId ? typesAt(options, branchId) : options.businessTypes;
  const branch = options.branches.find((b) => b.id === branchId);
  const notReady = options.enforced && !!branch && branch.types.length === 0;

  return {
    branches,
    branchId,
    setBranchId,
    typeId,
    setTypeId,
    /** Type choices for the select, with their classification so equal names stay apart. */
    typeChoices: choices.map((t) => ({ id: t.id, label: typeLabel({ type: t.name, subCategory: t.subCategory, category: t.category }) })),
    /** Show the type select: several choices, or none valid yet, or a document whose type is fixed. */
    showType: choices.length > 1 || (!!branchId && !choices.some((t) => t.id === typeId)) || !!doc?.linked,
    typeLocked: !!doc?.linked,
    /** The chosen branch has no type of business mapped, so entries cannot be made there. */
    notReady,
    noBranch: branches.length === 0,
  };
}

/** Says why an entry cannot be made at the chosen branch, or that the branch must be chosen. */
export const ENTRY_TEXT = {
  notReady: "No line of business is set up for this branch, so entries cannot be made here yet. An administrator maps it in Group Business.",
  noBranch:
    "You have no branch where you can make this entry. If your access comes only from a category, sub-category or type grant, an administrator needs to review it first.",
  locked: "Made from another document, so it keeps that document's line of business.",
};
