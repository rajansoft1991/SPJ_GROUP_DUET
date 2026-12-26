/** A deleted voucher, or a deleted or closed master, as the Recycle Bin lists it. */
export type BinItem = {
  kind: string;
  kindLabel: string;
  group: "voucher" | "master";
  id: string;
  number: string | null;
  date: string | null;
  name: string | null;
  amount: string | null;
  branch: string | null;
  /** When it was deleted, or when a master was last changed (closed). */
  when: string | null;
  by: string | null;
  /** A master that was closed, not deleted. */
  closed: boolean;
  canRestore: boolean;
  /** Where it shows again, inside the company; {id} stands for its id. */
  path: string;
};

/** A deleted branch location, business category, sub-category or type of the group. */
export type GroupBinItem = {
  level: "location" | "category" | "subCategory" | "type";
  id: string;
  code: string;
  name: string;
  parent: string | null;
  parentDeleted: boolean;
  when: string | null;
  by: string | null;
};

export const GROUP_LEVEL: Record<
  GroupBinItem["level"],
  { label: string; path: string }
> = {
  location: { label: "Branch location", path: "admin/group-branches" },
  category: { label: "Business category", path: "admin/business-categories" },
  subCategory: { label: "Business sub-category", path: "admin/sub-categories" },
  type: { label: "Type of business", path: "admin/business-types" },
};
