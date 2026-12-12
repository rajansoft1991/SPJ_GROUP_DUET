import { cn } from "@/lib/utils";

export function LogoMark({ className }: { className?: string }) {
  return (
    <span
      className={cn(
        "relative inline-flex size-8 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-primary text-primary-foreground shadow-sm",
        className,
      )}
      aria-hidden
    >
      <svg viewBox="0 0 24 24" className="size-[1.1rem]" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round">
        <path d="M12 3 3 7.5l9 4.5 9-4.5L12 3Z" />
        <path d="m3 12 9 4.5 9-4.5" opacity=".75" />
        <path d="m3 16.5 9 4.5 9-4.5" opacity=".5" />
      </svg>
    </span>
  );
}

export function Logo({ collapsed, className }: { collapsed?: boolean; className?: string }) {
  return (
    <span className={cn("flex min-w-0 items-center gap-2.5", className)}>
      <LogoMark />
      {!collapsed && (
        <span className="min-w-0 leading-none">
          <span className="block truncate text-[0.9375rem] font-semibold tracking-tight">SPJ ERP</span>
          <span className="mt-1 block truncate text-[0.6875rem] font-medium uppercase tracking-wider text-muted-foreground">
            SPJ Group
          </span>
        </span>
      )}
    </span>
  );
}
