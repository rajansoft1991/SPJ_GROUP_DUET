"use client";

import { useRouter } from "next/navigation";
import { useQueryClient } from "@tanstack/react-query";
import { KeyRound } from "lucide-react";
import { toast } from "sonner";
import { api } from "@/lib/api";
import { homeFor, useMe, useSignOut } from "@/lib/session";
import type { MeResponse } from "@/lib/types";
import { Skeleton } from "@/components/ui/display";
import { ChangePasswordForm } from "@/components/account/change-password-form";

export default function ChangePasswordPage() {
  const me = useMe();
  const router = useRouter();
  const qc = useQueryClient();
  const signOut = useSignOut();

  if (!me.data) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-56" />
        <Skeleton className="h-40" />
      </div>
    );
  }
  const forced = me.data.user.mustChangePassword;

  return (
    <div className="space-y-7">
      <div className="space-y-3">
        <span className="flex size-11 items-center justify-center rounded-full bg-primary/10 text-primary">
          <KeyRound className="size-5" />
        </span>
        <h1 className="text-2xl font-semibold tracking-tight">{forced ? "Set a new password to continue" : "Change your password"}</h1>
        <p className="text-sm text-muted-foreground">
          {forced
            ? "Your administrator asked you to choose your own password before using SPJ GROUP ERP."
            : `Signed in as ${me.data.user.email}.`}
        </p>
      </div>
      <ChangePasswordForm
        email={me.data.user.email}
        submitLabel={forced ? "Save and continue" : "Change password"}
        onDone={async (message) => {
          toast.success(message);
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
