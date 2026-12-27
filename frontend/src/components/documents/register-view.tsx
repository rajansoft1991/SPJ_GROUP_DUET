"use client";

import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { LayoutGrid, Table2 } from "lucide-react";
import { cn } from "@/lib/utils";

export type RegisterLayout = "table" | "card";

/** Card or table for a Common register. The choice lives in the address beside the filters. */
export function useRegisterLayout(): RegisterLayout {
  return useSearchParams().get("view") === "card" ? "card" : "table";
}

export function RegisterLayoutSwitch() {
  const layout = useRegisterLayout();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const setLayout = (next: RegisterLayout) => {
    const p = new URLSearchParams(params);
    if (next === "card") p.set("view", "card");
    else p.delete("view");
    router.replace(`${pathname}${p.size ? `?${p}` : ""}`, { scroll: false });
  };
  return (
    <div role="radiogroup" aria-label="Register view" className="inline-flex rounded-lg border bg-muted/50 p-0.5">
      {(
        [
          { value: "table", label: "Table", icon: Table2 },
          { value: "card", label: "Card", icon: LayoutGrid },
        ] as const
      ).map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={layout === o.value}
          onClick={() => setLayout(o.value)}
          className={cn(
            "flex h-8 items-center gap-1.5 rounded-md px-3 text-[0.8125rem] font-medium text-muted-foreground hover:text-foreground",
            layout === o.value && "bg-card text-foreground shadow-xs",
          )}
        >
          <o.icon className="size-3.5" />
          {o.label}
        </button>
      ))}
    </div>
  );
}

export type RegisterCard = {
  id: string;
  href: string;
  title: string;
  subtitle?: string;
  meta?: string;
  amount?: string;
  status?: React.ReactNode;
};

/** Cards for the same records the table shows. */
export function RegisterCards({ items }: { items: RegisterCard[] }) {
  return (
    <ul className="grid gap-3 p-4 sm:grid-cols-2 xl:grid-cols-3">
      {items.map((item) => (
        <li key={item.id} data-register-id={item.id}>
          <Link href={item.href} className="block rounded-lg border bg-card p-4 hover:bg-hover/60">
            <div className="flex items-start justify-between gap-3">
              <div className="min-w-0">
                <div className="font-medium">{item.title}</div>
                {item.subtitle && <div className="truncate text-sm text-muted-foreground">{item.subtitle}</div>}
                {item.meta && <div className="mt-1 text-[0.75rem] text-muted-foreground">{item.meta}</div>}
              </div>
              {item.status}
            </div>
            {item.amount && <div className="mt-3 text-right font-medium tabular-nums">{item.amount}</div>}
          </Link>
        </li>
      ))}
    </ul>
  );
}
