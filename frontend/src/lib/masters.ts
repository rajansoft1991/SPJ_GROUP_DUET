"use client";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { api } from "./api";
import { useCompany } from "@/components/shell/context";

// Types of the /c/{companyId}/masters API (MASTER-02: group masters).

/** What the signed-in user may do with a group master. Changing one needs the right given at the group. */
export type MasterRights = { view: boolean; create: boolean; edit: boolean };

export type MasterCard = { key: string; title: string; path: string; active: number; inactive: number; can: MasterRights };

export type MasterDashboard = {
  group: { id: string; name: string; companies: number };
  masters: MasterCard[];
};

export type UnitOfMeasure = {
  id: string;
  code: string;
  name: string;
  sortOrder: number;
  active: boolean;
  /** Items of this company that use the unit (other companies' items are not counted here). */
  items: number;
  updatedAt: string | null;
};

export type UnitsResponse = { units: UnitOfMeasure[]; can: MasterRights };

export type UnitStatus = "active" | "inactive" | "all";

export type UnitHistoryEntry = {
  at: string;
  action: string;
  details: Record<string, unknown>;
  userName: string | null;
  company: string | null;
};

export const UNIT_ACTION: Record<string, string> = {
  "master.uom_created": "Added",
  "master.uom_updated": "Renamed",
  "master.uom_deactivated": "Made inactive",
  "master.uom_reactivated": "Made active again",
};

export function useMasters<T>(path: string, enabled = true) {
  const { companyId } = useCompany();
  return useQuery({
    queryKey: ["masters", companyId, path],
    queryFn: ({ signal }) => api<T>(`/c/${companyId}/masters/${path}`, { signal }),
    enabled,
  });
}

/** Calls a masters endpoint of the current company and refreshes the master lists and item forms. */
export function useMastersCall() {
  const { companyId } = useCompany();
  const qc = useQueryClient();
  const call = useCallback(
    <T,>(path: string, method: "POST" | "PUT", body?: unknown) => api<T>(`/c/${companyId}/masters/${path}`, { method, body }),
    [companyId],
  );
  const refresh = useCallback(() => {
    qc.invalidateQueries({ queryKey: ["masters", companyId] });
    // The item form lists the active units.
    qc.invalidateQueries({ queryKey: ["inventory", companyId] });
  }, [qc, companyId]);
  return { call, refresh };
}
