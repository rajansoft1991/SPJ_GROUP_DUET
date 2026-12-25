"use client";

import { Trash2 } from "lucide-react";
import { toast } from "sonner";
import { costOf, formatAmount, parseQty, trimQty, type ItemRef } from "@/lib/manufacturing";
import { Button } from "@/components/ui/button";
import { Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Input } from "@/components/ui/form";
import { Lookup, useSeesCost } from "./shared";

export type EditLine = { key: string; item: ItemRef; qty: string; note: string };

let seq = 0;
export const newKey = () => `l${++seq}`;

/** Estimated cost of the lines at today's rates, in paise. */
export function linesCost(lines: EditLine[]) {
  return lines.reduce((s, l) => s + costOf(parseQty(l.qty) ?? BigInt(0), l.item.rate), BigInt(0));
}

/**
 * The components of a BOM or a production order: one row per item with its quantity and a note,
 * and a search box to add one. onHand, when given, shows what the branch holds of each item.
 */
export function LinesEditor({
  id,
  lines,
  setLines,
  errors,
  lookupPath,
  exclude,
  onHand,
  disabled,
}: {
  id: string;
  lines: EditLine[];
  setLines: (f: (ls: EditLine[]) => EditLine[]) => void;
  errors: Record<string, string>;
  lookupPath: (q: string) => string;
  exclude?: string;
  onHand?: Record<string, string>;
  disabled?: boolean;
}) {
  const cost = useSeesCost();
  const update = (key: string, patch: Partial<EditLine>) => setLines((ls) => ls.map((l) => (l.key === key ? { ...l, ...patch } : l)));
  return (
    <div className="overflow-hidden rounded-lg border">
      <div className="overflow-x-auto">
        <Table>
          <THead>
            <tr>
              <TH className="w-8">#</TH>
              <TH>Component</TH>
              <TH className="w-32 text-right">Quantity</TH>
              {onHand && <TH className="w-28 text-right">At branch</TH>}
              {cost && <TH className="w-28 text-right">Est. cost</TH>}
              <TH>Note</TH>
              <TH className="w-10" />
            </tr>
          </THead>
          <tbody>
            {lines.map((l, i) => {
              const q = parseQty(l.qty);
              const have = onHand ? parseQty(onHand[l.item.id] ?? "0") : null;
              const short = have !== null && q !== null && have < q;
              return (
                <TR key={l.key}>
                  <TD className="text-muted-foreground tabular-nums">{i + 1}</TD>
                  <TD>
                    <div className="font-medium">{l.item.name}</div>
                    <div className="text-[0.75rem] text-muted-foreground">
                      {l.item.code}
                      {cost && l.item.rate ? ` · ₹${l.item.rate} per ${l.item.unit}` : ` · ${l.item.unit}`}
                    </div>
                    {errors[`lines.${i}.itemId`] && <p className="text-[0.75rem] text-destructive">{errors[`lines.${i}.itemId`]}</p>}
                  </TD>
                  <TD className="text-right">
                    <div className="flex items-center justify-end gap-1.5">
                      <Input
                        aria-label={`Quantity of ${l.item.name}`}
                        inputMode="decimal"
                        className="h-8 w-24 text-right tabular-nums"
                        disabled={disabled}
                        aria-invalid={!!errors[`lines.${i}.qty`] || (l.qty !== "" && q === null)}
                        value={l.qty}
                        onChange={(e) => update(l.key, { qty: e.target.value })}
                      />
                      <span className="w-8 text-left text-[0.75rem] text-muted-foreground">{l.item.unit}</span>
                    </div>
                    {errors[`lines.${i}.qty`] && <p className="text-[0.75rem] text-destructive">{errors[`lines.${i}.qty`]}</p>}
                  </TD>
                  {onHand && (
                    <TD className={short ? "text-right font-medium text-destructive tabular-nums" : "text-right tabular-nums"}>
                      {have === null ? "—" : trimQty(have)}
                      {short && <div className="text-[0.6875rem] font-normal">Short</div>}
                    </TD>
                  )}
                  {cost && <TD className="text-right tabular-nums">{q === null ? "—" : formatAmount(costOf(q, l.item.rate))}</TD>}
                  <TD>
                    <Input
                      aria-label={`Note for ${l.item.name}`}
                      className="h-8"
                      maxLength={200}
                      disabled={disabled}
                      value={l.note}
                      onChange={(e) => update(l.key, { note: e.target.value })}
                    />
                  </TD>
                  <TD>
                    {!disabled && (
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label={`Remove ${l.item.name}`}
                        onClick={() => setLines((ls) => ls.filter((x) => x.key !== l.key))}
                      >
                        <Trash2 />
                      </Button>
                    )}
                  </TD>
                </TR>
              );
            })}
          </tbody>
        </Table>
      </div>
      {!disabled && (
        <div className="border-t bg-muted/30 p-2">
          <Lookup<ItemRef>
            module="manufacturing"
            id={id}
            ariaLabel="Add a component"
            className="h-9 text-[0.8125rem]"
            placeholder={lines.length >= 100 ? "Up to 100 components" : "Search goods by name or code to add a component…"}
            path={lookupPath}
            render={(it) => (
              <div className="flex w-full items-center justify-between gap-3">
                <span>
                  <span className="font-medium">{it.name}</span> <span className="text-muted-foreground">{it.code}</span>
                </span>
                <span className="text-[0.75rem] text-muted-foreground tabular-nums">
                  {cost && it.rate ? `₹${it.rate}/${it.unit}` : it.unit}
                </span>
              </div>
            )}
            onPick={(it) => {
              if (lines.length >= 100) return;
              if (it.id === exclude) {
                toast.info("The item being made cannot be one of its own components.");
                return;
              }
              const existing = lines.findIndex((l) => l.item.id === it.id);
              if (existing >= 0) {
                toast.info(`${it.name} is already on line ${existing + 1}.`);
                return;
              }
              setLines((ls) => [...ls, { key: newKey(), item: it, qty: "", note: "" }]);
            }}
          />
          {errors.lines && <p className="px-1 pt-1 text-[0.75rem] text-destructive">{errors.lines}</p>}
        </div>
      )}
    </div>
  );
}
