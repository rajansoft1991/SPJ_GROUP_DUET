"use client";

/**
 * The branch and type of business of an entry form (invoice, bill, order), started from the
 * working context chosen in the top bar. Shared by the three forms so they follow one rule:
 *
 * - an existing draft keeps its own branch and type; one made from another document (a quotation,
 *   an order, a goods receipt) cannot change either: both are the source's
 * - a new entry starts at the working branch when the user may make it there. When the working
 *   branch does not allow this entry, the form says so and the user picks a branch visibly: it
 *   never moves to another branch by itself, not even to the only one allowed
 * - with company level as the working context, a single allowed branch is taken; with several
 *   (or a branch still to be chosen in the top bar) the user picks
 * - the type is the working type when it is valid at the branch, otherwise the only type mapped
 *   at the branch; with several, the user picks. Only while the server's operational scope rule is
 *   off does an entry still fall back to the company's primary type, as it always did
 * - changing the working context while the form is open never changes the form: it shows a note
 *
 * See docs/OPERATIONAL_VIEWS.md (context resolution).
 */
import { useState } from "react";
import { useCompany } from "@/components/shell/context";
import { can } from "./permissions";
import { typeLabel } from "./operational-context";

export type BusinessTypeOption = {
  id: string;
  name: string;
  subCategory: string;
  category: string;
  primary: boolean;
};

type BranchOption = {
  id: string;
  name: string;
  code: string;
  canCreate: boolean;
  canEdit: boolean;
  types: string[];
};
type FormOptions = {
  branches: BranchOption[];
  businessTypes: BusinessTypeOption[];
  enforced: boolean;
};
/** A branch row of an entry form; unavailable marks the entry's own branch when it may no longer be used. */
export type EntryBranch = BranchOption & { unavailable?: boolean };

/** The type choices at a branch: only its mapped types while the rule is on. */
export function typesAt(
  options: FormOptions,
  branchId: string,
): BusinessTypeOption[] {
  if (!options.enforced) return options.businessTypes;
  const mapped = new Set(
    options.branches.find((b) => b.id === branchId)?.types ?? [],
  );
  return options.businessTypes.filter((t) => mapped.has(t.id));
}

export function startType(
  options: FormOptions,
  branchId: string,
  wanted: string | null,
): string {
  const choices = typesAt(options, branchId);
  if (wanted && choices.some((t) => t.id === wanted)) return wanted;
  const mapped = options.branches.find((b) => b.id === branchId)?.types ?? [];
  const atBranch = choices.filter((t) => mapped.includes(t.id));
  if (atBranch.length === 1) return atBranch[0].id;
  if (options.enforced) return "";
  return options.businessTypes.find((t) => t.primary)?.id ?? ""; // legacy, rule off
}

/** Where a new entry starts, given the working context. Exported for tests. */
export function startBranch(
  allowed: { id: string }[],
  working: string | null,
  pending: "branch" | "type" | null,
): { branchId: string; refused: boolean } {
  if (pending === "branch") return { branchId: "", refused: false };
  if (working) {
    if (allowed.some((b) => b.id === working))
      return { branchId: working, refused: false };
    return { branchId: "", refused: true }; // the working branch does not allow this entry
  }
  return {
    branchId: allowed.length === 1 ? allowed[0].id : "",
    refused: false,
  };
}

/** The refusal sentence for a form whose working branch does not allow the entry, else undefined. */
export function refusedText(
  refused: boolean,
  company: { branches: { id: string; name: string; code: string }[] },
  working: string | null,
) {
  const b = refused
    ? company.branches.find((x) => x.id === working)
    : undefined;
  return b
    ? `You cannot make this entry at ${b.name} (${b.code}), your working branch. Choose a branch here, or change your working context.`
    : undefined;
}

export function useEntryContext(
  options: FormOptions,
  doc?: {
    branch: { id: string; name?: string; code?: string };
    businessType: { id: string };
    linked: boolean;
    can?: { edit: boolean };
  },
  /** The form's resource: checks the user's current rights at the entry's own branch. */
  resource?: string,
) {
  const {
    company,
    perms,
    branchId: workingBranch,
    typeId: workingType,
    pending,
    operationalScope,
  } = useCompany();
  const allowed = options.branches.filter((b) =>
    doc ? b.canEdit : b.canCreate,
  );
  const [start] = useState(() =>
    doc
      ? { branchId: doc.branch.id, refused: false }
      : startBranch(allowed, workingBranch, pending),
  );
  // Pending when the form opened: the remembered branch or type was invalidated (or a branch is
  // still to be chosen). The entry then waits for a deliberate choice in this form: nothing is
  // picked for the user, not even the only option left, and nothing can be saved until chosen.
  const [awaiting] = useState(() => (doc ? null : pending));
  const [branchId, setBranch] = useState(start.branchId);
  const [typeChosen, setTypeChosen] = useState(false);
  const awaitingType = awaiting === "type" && !typeChosen;
  const [typeId, setType] = useState(
    () =>
      doc?.businessType.id ??
      (branchId && awaiting !== "type"
        ? startType(options, branchId, workingType)
        : ""),
  );
  const locked = !!doc?.linked;

  const setTypeId = (id: string) => {
    setType(id);
    setTypeChosen(true);
  };
  const setBranchId = (id: string) => {
    if (locked) return; // a linked draft keeps its source's branch
    setBranch(id);
    // Keep the type when it is still valid at the new branch. While a deliberate type choice is
    // awaited, nothing is derived for the user.
    setType((t) =>
      typesAt(options, id).some((x) => x.id === t)
        ? t
        : awaitingType
          ? ""
          : startType(options, id, workingType),
    );
  };

  // Whether the entry's own branch still takes this entry is worked out from the branch itself:
  // its row in the refreshed options (the server leaves out branches where the user may neither
  // make nor edit the entry) and the user's live rights. A missing row is a loss of access, never a
  // pass: the row only gives the branch's name for the message. The server checks again on save.
  const row = options.branches.find((b) => b.id === branchId);
  const rowAllows = !!row && (doc ? row.canEdit : row.canCreate);
  const rightAllows =
    !resource || can(perms, resource, doc ? "EDIT" : "CREATE", branchId);
  const revoked = !!branchId && !(rowAllows && rightAllows);
  // A saved draft is changed where it is saved: the server needs EDIT at that branch (CheckSource:
  // the ordinary right, and while the rule is on only a grant whose place is stated) whatever new
  // branch is chosen. So that right is tracked on its own, from the user's live rights at the saved
  // branch and the document's own edit flag as last fetched: a known denial from either blocks
  // saving, and choosing another branch never lifts it. The options row is not used here: a branch
  // that is closed or no longer mapped may be missing from the options while the draft can still be
  // corrected from it.
  const sourceEdit =
    !doc ||
    ((!resource || can(perms, resource, "EDIT", doc.branch.id)) &&
      doc.can?.edit !== false);
  const sourceKnown = doc
    ? (options.branches.find((b) => b.id === doc.branch.id) ??
      company.branches.find((b) => b.id === doc.branch.id) ??
      doc.branch)
    : undefined;
  const sourceName = sourceKnown
    ? `${sourceKnown.name ?? "the branch where it is saved"}${sourceKnown.code ? ` (${sourceKnown.code})` : ""}`
    : "";
  const known =
    row ??
    company.branches.find((b) => b.id === branchId) ??
    (doc && doc.branch.id === branchId ? doc.branch : undefined);
  const ownName: { name: string; code?: string } = {
    name: known?.name ?? "this branch",
    code:
      known && "code" in known && typeof known.code === "string"
        ? known.code
        : undefined,
  };

  // The entry's own branch stays listed (and selected) even when the user may no longer use it
  // there, marked as not available, so the select never shows another branch while the entry still
  // holds this one. The user moves it only by choosing an allowed branch.
  const branches: EntryBranch[] =
    branchId && !allowed.some((b) => b.id === branchId)
      ? [
          ...allowed,
          {
            ...(row ?? {
              id: branchId,
              code: ownName.code ?? "",
              canCreate: false,
              canEdit: false,
              types: [],
            }),
            name: `${ownName.name}${ownName.code ? ` (${ownName.code})` : ""}: not available`,
            unavailable: true,
          },
        ]
      : allowed;

  const choices = branchId ? typesAt(options, branchId) : options.businessTypes;
  const branch = row;
  const notReady = options.enforced && !!branch && branch.types.length === 0;
  const workingName = company.branches.find((b) => b.id === workingBranch);

  // The line of business is checked against the current options at every render, not only when
  // the form opened: a type no longer mapped at the branch (rule on), a type missing, or a type no
  // longer known, blocks saving until a valid one is chosen. With the rule off an omitted type
  // still takes the company's primary on the server, as documented.
  const typeKnown = options.businessTypes.find((t) => t.id === typeId);
  const typeValid = options.enforced
    ? !!typeId && choices.some((t) => t.id === typeId)
    : !typeId || !!typeKnown;
  const typeBlocked =
    !!branchId && !revoked && !notReady && !awaitingType && !typeValid;
  const typeName = typeKnown
    ? typeKnown.name
    : "The line of business last chosen";
  const typeText = !typeBlocked
    ? null
    : locked
      ? `This entry keeps the line of business of the document it was made from (${typeName}), which is no longer set up at ${ownName.name}. It cannot be saved until an administrator sets it up again.`
      : typeId
        ? `${typeName} is no longer set up at ${ownName.name}. Choose a line of business that is, before saving.`
        : `Choose the line of business for this entry before saving.`;
  // The type select lists the current value even when it is not a valid choice, marked as such,
  // so what is shown is always what would be sent.
  const typeRows = choices.map((t) => ({
    id: t.id,
    label: typeLabel({
      type: t.name,
      subCategory: t.subCategory,
      category: t.category,
    }),
    unavailable: false,
  }));
  if (typeId && !choices.some((t) => t.id === typeId))
    typeRows.push({
      id: typeId,
      label: `${typeKnown ? typeLabel({ type: typeKnown.name, subCategory: typeKnown.subCategory, category: typeKnown.category }) : "Line of business"}: not available here`,
      unavailable: true,
    });

  // The working context changed after the form opened (no remount): the form keeps its own.
  const differs =
    !doc &&
    !!workingBranch &&
    !!branchId &&
    (workingBranch !== branchId ||
      (!!workingType && !!typeId && workingType !== typeId));

  return {
    branches,
    branchId,
    setBranchId,
    typeId,
    setTypeId,
    /** Type choices for the select, with their classification so equal names stay apart. */
    typeChoices: typeRows,
    /** Show the type select: several choices, none valid yet, a fixed type, or one the user has just chosen here. */
    showType:
      choices.length > 1 ||
      (!!branchId && !choices.some((t) => t.id === typeId)) ||
      locked ||
      awaitingType ||
      typeBlocked ||
      typeChosen,
    typeLocked: locked,
    branchLocked: locked,
    /** The chosen branch has no type of business mapped, so entries cannot be made there. */
    notReady,
    noBranch: branches.length === 0,
    /**
     * Saving (draft or approve) is not possible yet: no branch, a branch or type still to be chosen
     * deliberately, a branch where the user may no longer make this entry, or a branch not set up.
     * The forms disable their save buttons and send nothing while this is true.
     */
    blocked:
      !branchId ||
      awaitingType ||
      revoked ||
      notReady ||
      typeBlocked ||
      !sourceEdit,
    /** Sentence for the form when the working branch does not allow this entry, else null. */
    refused:
      start.refused && !branchId && workingName
        ? `You cannot make this entry at ${workingName.name} (${workingName.code}), your working branch. Choose a branch below, or change your working context.`
        : null,
    /** Sentence while a branch or line of business must still be chosen here; gone once chosen. */
    pendingText:
      awaiting === "branch" && !branchId
        ? "Choose the branch for this entry below. Your working branch is not chosen, or the one you last used is no longer available."
        : awaitingType
          ? "The line of business you last used is no longer valid at this branch. Choose it again below."
          : null,
    /** Sentence when the user may no longer make or edit this entry at its branch. */
    revokedText: !sourceEdit
      ? `You can no longer edit this saved draft at ${sourceName}, where it is saved. Choosing another branch cannot restore it: the draft is changed where it is saved. What you typed is kept, but it cannot be saved until your access there is restored.`
      : revoked
        ? revokedText(ownName, !!doc, !row)
        : null,
    /** Sentence while the line of business is missing or no longer valid here; gone once chosen. */
    typeText,
    /** Sentence when the working context changed after this form opened. */
    differsText: differs
      ? "Your working context changed after this form opened. This entry stays at the branch and line of business shown here."
      : null,
    /** Compatibility mode: where this form accepts what the selector would not, say so. */
    compatText:
      !options.enforced && branch && !locked
        ? branch.types.length === 0
          ? "Compatibility mode: no line of business is set up for this branch, so the entry takes the company's primary line of business, as before. Once the rule is switched on, entries here will be refused until the branch is mapped."
          : typeId && !branch.types.includes(typeId)
            ? "Compatibility mode: this line of business is not set up at this branch. The server accepts it for now; once the rule is switched on, it will be refused here."
            : null
        : null,
    mode: operationalScope,
  };
}

export function revokedText(
  b: { name: string; code?: string },
  editing: boolean,
  gone = false,
) {
  const why = gone
    ? "it is no longer offered to you for this entry"
    : "your access changed after this form opened";
  return `You can no longer ${editing ? "edit this entry" : "make this entry"} at ${b.name}${b.code ? ` (${b.code})` : ""}: ${why}. What you typed is kept, but it cannot be saved there. Choose another branch, or ask an administrator.`;
}

/**
 * For forms that pick their branch without useEntryContext (journals, payments, stock documents,
 * notes, goods receipts): whether saving is blocked at the chosen branch, and why. Rights are read
 * live, as above. Where the rows come from the form's refreshed options (they carry canCreate and
 * canEdit), a branch missing from them, or no longer allowing the entry, blocks saving too: a
 * failed lookup is never a pass. Notes and goods receipts pass a single row for their source's
 * branch, with no flags, and are judged by the live rights alone.
 */
export function useBranchGuard(
  resource: string,
  branchId: string,
  editing: boolean,
  branches: {
    id: string;
    name: string;
    code?: string;
    canCreate?: boolean;
    canEdit?: boolean;
  }[],
  fromOptions = false,
) {
  const { perms, company } = useCompany();
  const row = branches.find((x) => x.id === branchId);
  const rowAllows = fromOptions
    ? !!row && !!(editing ? row.canEdit : row.canCreate)
    : true;
  const revoked =
    !!branchId &&
    !(rowAllows && can(perms, resource, editing ? "EDIT" : "CREATE", branchId));
  const known = row ?? company.branches.find((x) => x.id === branchId);
  const name = { name: known?.name ?? "this branch", code: known?.code };
  return {
    blocked: !branchId || revoked,
    revokedText: revoked
      ? revokedText(name, editing, fromOptions && !row)
      : null,
  };
}

/**
 * The branch list of a form that picks its own branch: the allowed branches, plus the entry's own
 * branch when it is no longer allowed (or no longer offered), marked as not available, so the
 * select keeps showing the branch the entry still holds and never another one.
 */
export function withOwnBranch<
  B extends { id: string; name: string; code?: string },
>(
  allowed: B[],
  all: B[],
  branchId: string,
  company: { branches: { id: string; name: string; code: string }[] },
): (B & { unavailable?: boolean })[] {
  if (!branchId || allowed.some((b) => b.id === branchId)) return allowed;
  const row = all.find((b) => b.id === branchId);
  const known = row ?? company.branches.find((b) => b.id === branchId);
  const label = `${known?.name ?? "This branch"}${known?.code ? ` (${known.code})` : ""}: not available`;
  return [
    ...allowed,
    {
      ...(row ?? ({ id: branchId, code: known?.code ?? "" } as unknown as B)),
      name: label,
      unavailable: true,
    },
  ];
}

/**
 * Keeps a form open once it has been shown, even when the condition that let it open (a right
 * read from a refreshed permission list, or a document's edit flag after a refetch) turns false:
 * replacing an open form with a notice would lose what was typed. Saving is then blocked by the
 * form itself, with the reason, and the server checks again.
 */
export function useKeepOpen(open: boolean) {
  const [was, setWas] = useState(open);
  if (open && !was) setWas(true);
  return open || was;
}

/** Says why an entry cannot be made at the chosen branch, or that the branch must be chosen. */
export const ENTRY_TEXT = {
  notReady:
    "No line of business is set up for this branch, so entries cannot be made here yet. An administrator maps it in Group Business.",
  noBranch:
    "You have no branch where you can make this entry. If your access comes only from a category, sub-category or type grant, an administrator needs to review it first.",
  locked:
    "Made from another document, so it keeps that document's branch and line of business.",
};
