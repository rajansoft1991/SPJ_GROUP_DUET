import { Building, Factory, MapPin, Store, Warehouse, type LucideIcon } from "lucide-react";
import type { BranchKind } from "@/lib/types";

/** The icon for each kind of branch. The branch is chosen in the context selector. */
export const BRANCH_ICON: Record<BranchKind, LucideIcon> = {
  head_office: Building,
  branch: MapPin,
  plant: Factory,
  warehouse: Warehouse,
  store: Store,
  office: Building,
};
