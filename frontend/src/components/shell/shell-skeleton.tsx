import { Skeleton } from "@/components/ui/display";

/** Placeholder for the app shell while the user's companies and permissions load. */
export function ShellSkeleton() {
  return (
    <div aria-busy="true" aria-label="Loading">
      <div className="sk-side fixed inset-y-0 left-0 border-r bg-sidebar">
        <div className="flex h-14 items-center gap-2.5 border-b px-4">
          <Skeleton className="size-8 shrink-0 rounded-lg" />
          <Skeleton className="sk-side-label h-4 w-24" />
        </div>
        <div className="space-y-2.5 p-3">
          {Array.from({ length: 9 }).map((_, i) => (
            <Skeleton key={i} className="h-8" />
          ))}
        </div>
      </div>
      <div className="sk-main">
        <div className="flex h-14 items-center gap-3 border-b px-4">
          <Skeleton className="h-8 w-44" />
          <div className="flex-1" />
          <Skeleton className="hidden h-9 w-56 md:block" />
          <Skeleton className="size-8 rounded-full" />
        </div>
        <div className="sk-hbar h-12 border-b" />
        <div className="mx-auto max-w-[1600px] space-y-6 px-4 py-8 sm:px-6 lg:px-8">
          <Skeleton className="h-4 w-40" />
          <Skeleton className="h-8 w-72" />
          <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
            {Array.from({ length: 4 }).map((_, i) => (
              <Skeleton key={i} className="h-28 rounded-xl" />
            ))}
          </div>
          <Skeleton className="h-72 rounded-xl" />
        </div>
      </div>
    </div>
  );
}
