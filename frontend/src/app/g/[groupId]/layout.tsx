"use client";

import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { LogOut } from "lucide-react";
import { Suspense, useEffect } from "react";
import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { useMe, useSignOut } from "@/lib/session";
import type { Action } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Avatar, Card, Skeleton } from "@/components/ui/display";
import { AuthThemeToggle } from "@/components/ui/theme-switch";
import { Logo } from "@/components/shell/logo";
import { GroupMastersContext } from "@/components/masters/scope";

type Session = { group: { id: string; name: string }; permissions: Record<string, Action[]> };

/** Group masters: no company, branch, business or financial year is chosen. */
export default function GroupMastersLayout({ children }: { children: React.ReactNode }) {
  return (
    <Suspense fallback={<Skeleton className="m-8 h-40 rounded-xl" />}>
      <GroupMastersShell>{children}</GroupMastersShell>
    </Suspense>
  );
}

function GroupMastersShell({ children }: { children: React.ReactNode }) {
  const { groupId } = useParams<{ groupId: string }>();
  const me = useMe();
  const router = useRouter();
  const signOut = useSignOut();
  const session = useQuery({
    queryKey: ["masters-session", groupId],
    queryFn: ({ signal }) => api<Session>(`/g/${groupId}/masters/session`, { signal }),
    enabled: !!me.data && !!groupId,
    retry: false,
  });

  useEffect(() => {
    if (me.data?.user.mustChangePassword) router.replace("/change-password");
    else if (me.data?.user.mfaSetupRequired) router.replace("/setup-two-step");
  }, [me.data, router]);

  return (
    <div className="min-h-screen">
      <header className="sticky top-0 z-10 border-b bg-topbar backdrop-blur-md">
        <div className="mx-auto flex h-14 max-w-6xl items-center gap-3 px-4 sm:px-6">
          <Logo />
          <div className="flex-1" />
          <Link href="/select-company" className="text-sm text-muted-foreground hover:text-foreground">
            Choose a company
          </Link>
          <AuthThemeToggle />
          {me.data && (
            <div className="flex items-center gap-2">
              <Avatar name={me.data.user.fullName} />
              <span className="hidden text-sm font-medium sm:inline">{me.data.user.fullName}</span>
            </div>
          )}
          <Button variant="ghost" size="sm" aria-label="Sign out" onClick={signOut}>
            <LogOut />
            <span className="hidden sm:inline">Sign out</span>
          </Button>
        </div>
      </header>
      <main className="mx-auto max-w-6xl px-4 py-8 sm:px-6">
        {session.isPending && <Skeleton className="h-40 rounded-xl" />}
        {session.isError && (
          <Card className="px-6 py-12 text-center text-sm text-muted-foreground">
            You cannot open the Master Dashboard for this group.
          </Card>
        )}
        {session.data && (
          <GroupMastersContext.Provider
            value={{ groupId, name: session.data.group.name, permissions: session.data.permissions ?? {} }}
          >
            {children}
          </GroupMastersContext.Provider>
        )}
      </main>
    </div>
  );
}
