"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";
import { useQueryClient } from "@tanstack/react-query";
import { ShieldCheck } from "lucide-react";
import { api } from "@/lib/api";
import { homeFor, useMe, useSignOut } from "@/lib/session";
import type { MeResponse } from "@/lib/types";
import { Skeleton } from "@/components/ui/display";
import { TwoStepSetup } from "@/components/account/two-step";

/** Shown after sign-in when an administrator requires two-step sign-in and it is not set up yet. */
export default function SetupTwoStepPage() {
  const me = useMe();
  const router = useRouter();
  const qc = useQueryClient();
  const signOut = useSignOut();

  useEffect(() => {
    if (!me.data) return;
    if (me.data.user.mustChangePassword) router.replace("/change-password");
    else if (!me.data.user.mfaSetupRequired) router.replace(homeFor(me.data));
  }, [me.data, router]);

  if (!me.data || !me.data.user.mfaSetupRequired) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-56" />
        <Skeleton className="h-40" />
      </div>
    );
  }

  return (
    <div className="space-y-7">
      <div className="space-y-3">
        <span className="flex size-11 items-center justify-center rounded-full bg-primary/10 text-primary">
          <ShieldCheck className="size-5" />
        </span>
        <h1 className="text-2xl font-semibold tracking-tight">Set up two-step sign-in to continue</h1>
        <p className="text-sm text-muted-foreground">
          Your administrator requires a code from an authenticator app each time you sign in. Signed in as {me.data.user.email}.
        </p>
      </div>
      <TwoStepSetup
        email={me.data.user.email}
        doneLabel="I have saved them, continue"
        onDone={async () => {
          const fresh = await api<MeResponse>("/me");
          qc.setQueryData(["me"], fresh);
          router.replace(homeFor(fresh));
        }}
      />
      <button type="button" onClick={signOut} className="text-sm font-medium text-muted-foreground hover:text-foreground">
        Sign out instead
      </button>
    </div>
  );
}
