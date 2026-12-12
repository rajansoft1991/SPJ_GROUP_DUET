"use client";

import { Building, ChevronDown, Factory, Layers, MapPin, Store, Warehouse, type LucideIcon } from "lucide-react";
import { BRANCH_KIND_LABEL, type BranchKind } from "@/lib/types";
import { cn } from "@/lib/utils";
import {
  DropdownMenu,
  DropdownMenuCheckItem,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/overlay";
import { useCompany } from "./context";

export const BRANCH_ICON: Record<BranchKind, LucideIcon> = {
  head_office: Building,
  branch: MapPin,
  plant: Factory,
  warehouse: Warehouse,
  store: Store,
  office: Building,
};

/** Working branch or location. Users limited to some branches never see "All branches". */
export function BranchPicker({ className }: { className?: string }) {
  const { company, branchId, setBranchId } = useCompany();
  const current = company.branches.find((b) => b.id === branchId);
  const Icon = current ? BRANCH_ICON[current.kind] : Layers;
  const label = current?.name ?? "All branches";
  const fixed = !company.allBranches && company.branches.length <= 1;

  return (
    <DropdownMenu modal={false}>
      <DropdownMenuTrigger
        disabled={fixed}
        className={cn(
          "flex h-9 min-w-0 max-w-[13rem] items-center gap-2 rounded-lg border bg-card px-2.5 text-sm shadow-xs transition-colors hover:bg-hover disabled:opacity-100 disabled:hover:bg-card data-[state=open]:bg-hover",
          className,
        )}
        aria-label="Switch branch or location"
      >
        <Icon className="size-4 shrink-0 text-muted-foreground" />
        <span className="truncate">{label}</span>
        {!fixed && <ChevronDown className="size-3.5 shrink-0 text-muted-foreground" />}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-64">
        <DropdownMenuLabel>Branch or location</DropdownMenuLabel>
        {company.allBranches && (
          <>
            <DropdownMenuCheckItem checked={branchId === null} onSelect={() => setBranchId(null)}>
              <Layers />
              <span className="flex-1">All branches</span>
            </DropdownMenuCheckItem>
            <DropdownMenuSeparator />
          </>
        )}
        {company.branches.map((b) => {
          const BIcon = BRANCH_ICON[b.kind];
          return (
            <DropdownMenuCheckItem key={b.id} checked={b.id === branchId} onSelect={() => setBranchId(b.id)}>
              <BIcon />
              <span className="min-w-0 flex-1">
                <span className="block truncate">{b.name}</span>
                <span className="block text-[0.71875rem] text-muted-foreground">
                  {BRANCH_KIND_LABEL[b.kind]} · {b.code}
                </span>
              </span>
            </DropdownMenuCheckItem>
          );
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
