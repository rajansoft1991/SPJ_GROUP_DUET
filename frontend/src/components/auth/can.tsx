"use client";

import { can } from "@/lib/permissions";
import type { Action } from "@/lib/types";
import { useCompany } from "@/components/shell/context";

/** Renders children only when the user may perform the action in the current company and branch. */
export function Can({
  resource,
  action,
  children,
  fallback = null,
}: {
  resource: string;
  action: Action;
  children: React.ReactNode;
  fallback?: React.ReactNode;
}) {
  const { perms, branchId } = useCompany();
  return <>{can(perms, resource, action, branchId) ? children : fallback}</>;
}

export function useCan() {
  const { perms, branchId } = useCompany();
  return (resource: string, action: Action) => can(perms, resource, action, branchId);
}
