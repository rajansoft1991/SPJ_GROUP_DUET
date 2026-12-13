"use client";

import { useRouter } from "next/navigation";
import { useEffect } from "react";
import { homeFor, useMe } from "@/lib/session";
import { LogoMark } from "@/components/shell/logo";

/** Sends the user to their last company, the company picker, or a pending password change. */
export default function Home() {
  const me = useMe();
  const router = useRouter();

  useEffect(() => {
    if (me.data) router.replace(homeFor(me.data));
  }, [me.data, router]);

  return (
    <div className="flex min-h-screen flex-col items-center justify-center gap-4">
      <LogoMark className="size-11 animate-pulse rounded-xl" />
      <p className="text-sm text-muted-foreground">{me.isError ? "Could not load your account." : "Opening SPJ GROUP ERP…"}</p>
    </div>
  );
}
