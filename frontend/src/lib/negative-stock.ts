import { ApiError } from "./api";
import { can } from "./permissions";
import type { PermissionsResponse } from "./types";

/** True when this shortage can be posted anyway with the override right at the branch. */
export function canOverrideNegative(
  p: PermissionsResponse | undefined,
  branchId?: string | null,
) {
  return can(p, "inventory.negative_stock", "APPROVE", branchId);
}

export function isShortStock(e: unknown) {
  return e instanceof ApiError && e.code === "short_stock";
}
