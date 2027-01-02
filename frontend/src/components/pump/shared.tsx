"use client";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { useCompany } from "@/components/shell/context";

/** The Fuel station screens' calls, shared by pump.tsx and correction.tsx. */
export function usePump<T>(path: string, enabled = true) {
  const { companyId } = useCompany();
  return useQuery({ queryKey: ["pump", companyId, path], queryFn: ({ signal }) => api<T>(`/c/${companyId}/pump/${path}`, { signal }), enabled });
}
export function usePumpCall() {
  const { companyId } = useCompany();
  const qc = useQueryClient();
  return {
    call: <T,>(path: string, method: "POST" | "PUT", body?: unknown) => api<T>(`/c/${companyId}/pump/${path}`, { method, body }),
    /** Reads a pump document straight from the server, never from the cache. */
    read: <T,>(path: string) => api<T>(`/c/${companyId}/pump/${path}`),
    refresh: () => qc.invalidateQueries({ queryKey: ["pump", companyId] }),
    /** Puts what a save answered into the cache, so a form remounts from the version the server confirmed. */
    put: <T,>(path: string, data: T) => qc.setQueryData(["pump", companyId, path], data),
  };
}

export function useAllowed(res: string) {
  const { perms } = useCompany();
  return perms.modules.includes("pump") && !!perms.permissions[res]?.includes("VIEW");
}

