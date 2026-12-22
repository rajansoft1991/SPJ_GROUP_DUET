"use client";

import { Button } from "@/components/ui/button";
import { Alert } from "@/components/ui/display";

export function RequestIdentityAlert({ error, onRetry }: { error: string; onRetry: () => void }) {
  if (!error) return null;
  return (
    <Alert tone="error" title="This entry cannot be saved yet">
      <p>{error}</p>
      <Button type="button" variant="outline" size="sm" className="mt-2" onClick={onRetry}>
        Try again
      </Button>
    </Alert>
  );
}
