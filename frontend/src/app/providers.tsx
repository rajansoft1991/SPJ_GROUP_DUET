"use client";

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { watchSessionChange } from "@/lib/session-change";
import { discardEndedSession } from "@/lib/unsaved";
import { Toaster } from "sonner";
import { TooltipProvider } from "@/components/ui/overlay";
import { PreferencesProvider, usePreferences } from "@/lib/preferences";

function ThemedToaster() {
  const { resolvedTheme } = usePreferences();
  return <Toaster theme={resolvedTheme} position="top-right" richColors closeButton />;
}

export function Providers({ children }: { children: React.ReactNode }) {
  const [client] = useState(
    () =>
      new QueryClient({
        defaultOptions: {
          queries: { refetchOnWindowFocus: false, retry: 1 },
          // Send once immediately even if the browser reports offline. Let the
          // editor show network errors instead of replaying writes on reconnect.
          mutations: { networkMode: "always", retry: false },
        },
      }),
  );
  useEffect(() => watchSessionChange(() => {
    // Hide the previous user's DOM immediately, even if the network is down.
    document.documentElement.hidden = true;
    discardEndedSession();
    client.clear();
    // A full load also discards the router cache and any draft component state.
    window.location.replace("/login");
  }), [client]);

  return (
    <QueryClientProvider client={client}>
      <PreferencesProvider>
        <TooltipProvider delayDuration={250}>
          {children}
          <ThemedToaster />
        </TooltipProvider>
      </PreferencesProvider>
    </QueryClientProvider>
  );
}
