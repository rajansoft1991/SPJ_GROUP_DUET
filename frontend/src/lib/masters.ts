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
  /** Goes up by one with each change; a change names the version it was made from. */
  version: number;
};

/** A unit as it is now: the answer to a change, and the details of a 409 when someone changed it first. */
export type UnitState = { id: string; code: string; name: string; active: boolean; version: number };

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

/**
 * Everything one history or audit entry of a unit changed, in words, in a fixed order: the name,
 * then the status. An entry that renamed a unit and changed its status in one save (written by this
 * version, or an older entry that only named the status in its action) lists both.
 */
export function unitChanges(action: string, details: Record<string, unknown>): string[] {
  if (action === "master.uom_created") return [`added as ${String(details.name ?? "")}`];
  const parts: string[] = [];
  const name = details.name as { from?: unknown; to?: unknown } | undefined;
  if (name && typeof name === "object") parts.push(`renamed from ${String(name.from ?? "")} to ${String(name.to ?? "")}`);
  const active = details.active as { from?: unknown; to?: unknown } | undefined;
  const nowActive =
    active && typeof active === "object" && active.from !== active.to
      ? !!active.to
      : action === "master.uom_deactivated"
        ? false
        : action === "master.uom_reactivated"
          ? true
          : null;
  if (nowActive !== null) parts.push(nowActive ? "made active again" : "made inactive");
  return parts;
}

/**
 * Why a unit code cannot be used, or null when it can. The code is only put in capitals; nothing
 * is removed or cut, so KG25 is refused rather than turned into KG.
 */
export function unitCodeProblem(raw: string, submitted: boolean): string | null {
  const code = raw.trim().toUpperCase();
  if (/[^A-Z]/.test(code)) return "Use only the letters A to Z, no digits, spaces or punctuation. The code cannot change later.";
  if (!submitted) return null;
  if (code.length < 2 || code.length > 8) return code ? `Use 2 to 8 letters; this has ${code.length}.` : "Enter 2 to 8 capital letters, such as KGS.";
  return null;
}
