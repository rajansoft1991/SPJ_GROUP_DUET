"use client";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";
import { api } from "./api";
import { toast } from "sonner";
import { announceSessionChange } from "./session-change";
import { confirmLeave, discardEndedSession } from "./unsaved";
import { usePreferences, type Preferences } from "./preferences";
import type { MeResponse, PermissionsResponse } from "./types";

export function useMe(enabled = true) {
  return useQuery({
    queryKey: ["me"],
    queryFn: () => api<MeResponse>("/me"),
    staleTime: 60_000,
    enabled,
  });
}

export function usePermissions(companyId: string | undefined) {
  return useQuery({
    queryKey: ["permissions", companyId],
    queryFn: () => api<PermissionsResponse>(`/c/${companyId}/me/permissions`),
    enabled: !!companyId,
    staleTime: 60_000,
    retry: (count, err) => (err as { status?: number })?.status !== 403 && count < 2,
  });
}

export function useSignOut() {
  const qc = useQueryClient();
  return async () => {
    if (!confirmLeave("Signing out")) return;
    try {
      await api("/auth/logout", { method: "POST" });
    } catch {
      toast.error("Sign-out could not be confirmed. Reconnect and try again before leaving this device.");
      return;
    }
    announceSessionChange();
    discardEndedSession();
    qc.clear();
    // A full page load on purpose, so nothing of the signed-out user stays in memory.
    window.location.replace("/login");
  };
}

const LAST_COMPANY_KEY = "spj-last-company";

export function rememberCompany(id: string) {
  try {
    localStorage.setItem(LAST_COMPANY_KEY, id);
  } catch {}
}

export function lastCompany(): string | null {
  try {
    return localStorage.getItem(LAST_COMPANY_KEY);
  } catch {
    return null;
  }
}

/** Where to go after sign-in: forced password change, forced two-step setup, the requested page, the last company, or the picker. */
export function homeFor(me: MeResponse, next?: string | null) {
  if (me.user.mustChangePassword) return "/change-password";
  if (me.user.mfaSetupRequired) return "/setup-two-step";
  if (next && next.startsWith("/") && !next.startsWith("//") && !next.startsWith("/login")) return next;
  const ids = new Set(me.companies.map((c) => c.id));
  const last = lastCompany();
  if (last && ids.has(last)) return `/c/${last}/dashboard`;
  if (me.user.defaultCompanyId && ids.has(me.user.defaultCompanyId)) return `/c/${me.user.defaultCompanyId}/dashboard`;
  if (me.companies.length === 1) return `/c/${me.companies[0].id}/dashboard`;
  return "/select-company";
}

/** Loads the signed-in user's saved UI preferences and saves later changes to the server. */
export function PreferencesSync({ me }: { me: MeResponse | undefined }) {
  const { hydrateFromServer, setPersist } = usePreferences();
  const timer = useRef<number | undefined>(undefined);

  useEffect(() => {
    if (!me) return;
    hydrateFromServer(me.user.preferences);
    setPersist((p: Preferences) => {
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(() => {
        api("/me/preferences", { method: "PUT", body: p }).catch(() => undefined);
      }, 600);
    });
    return () => {
      window.clearTimeout(timer.current);
      setPersist(null);
    };
  }, [me, hydrateFromServer, setPersist]);

  return null;
}
