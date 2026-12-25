"use client";

import { Trash2 } from "lucide-react";
import { toast } from "sonner";
import { costOf, formatAmount, parseFixed, parseQty, type ItemRef } from "@/lib/manufacturing";
import { Button } from "@/components/ui/button";
import { Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Input } from "@/components/ui/form";
import { newKey } from "./lines-editor";
import { Lookup, useSeesCost } from "./shared";

export type EditOutput = { key: string; item: ItemRef; qty: string; rate: string; note: string };

/** The value of the by-products at their rates, in paise. */
export function outputsValue(outputs: EditOutput[]) {
  return outputs.reduce((s, o) => (parseFixed(o.rate || "0", 2) === null ? s : s + costOf(parseQty(o.qty) ?? BigInt(0), o.rate || "0")), BigInt(0));
}

/**
 * By-products and scrap of a production order: other goods that come out of making it, each with
 * its quantity and the rate per unit it comes into stock at. Their value comes off the cost of the
 * finished goods. exclude lists the items that cannot be one (the item made and its components).
 */
export function OutputsEditor({
  id,
  outputs,
  setOutputs,
  errors,
  lookupPath,
  exclude,
}: {
  id: string;
  outputs: EditOutput[];
  setOutputs: (f: (os: EditOutput[]) => EditOutput[]) => void;
  errors: Record<string, string>;
  lookupPath: (q: string) => string;
  exclude: Set<string>;
}) {
  const cost = useSeesCost();
  const update = (key: string, patch: Partial<EditOutput>) => setOutputs((os) => os.map((o) => (o.key === key ? { ...o, ...patch } : o)));
  return (
    <div className="overflow-hidden rounded-lg border">
      {outputs.length > 0 && (
        <div className="overflow-x-auto">
          <Table>
            <THead>
              <tr>
                <TH className="w-8">#</TH>
                <TH>By-product or scrap</TH>
                <TH className="w-32 text-right">Quantity</TH>
                {cost && <TH className="w-28 text-right">Rate</TH>}
                {cost && <TH className="w-28 text-right">Value</TH>}
                <TH>Note</TH>
                <TH className="w-10" />
              </tr>
            </THead>
            <tbody>
              {outputs.map((o, i) => {
                const q = parseQty(o.qty);
                const r = parseFixed(o.rate || "0", 2);
                return (
                  <TR key={o.key}>
                    <TD className="text-muted-foreground tabular-nums">{i + 1}</TD>
                    <TD>
                      <div className="font-medium">{o.item.name}</div>
                      <div className="text-[0.75rem] text-muted-foreground">
                        {o.item.code}
                        {cost && o.item.rate ? ` · stock cost ₹${o.item.rate} per ${o.item.unit}` : ` · ${o.item.unit}`}
                      </div>
                      {errors[`outputs.${i}.itemId`] && <p className="text-[0.75rem] text-destructive">{errors[`outputs.${i}.itemId`]}</p>}
                    </TD>
                    <TD className="text-right">
                      <div className="flex items-center justify-end gap-1.5">
                        <Input
                          aria-label={`Quantity of ${o.item.name}`}
                          inputMode="decimal"
                          className="h-8 w-24 text-right tabular-nums"
                          aria-invalid={!!errors[`outputs.${i}.qty`] || (o.qty !== "" && q === null)}
                          value={o.qty}
                          onChange={(e) => update(o.key, { qty: e.target.value })}
                        />
                        <span className="w-8 text-left text-[0.75rem] text-muted-foreground">{o.item.unit}</span>
                      </div>
                      {errors[`outputs.${i}.qty`] && <p className="text-[0.75rem] text-destructive">{errors[`outputs.${i}.qty`]}</p>}
                    </TD>
                    {cost && (
                      <TD className="text-right">
                        <Input
                          aria-label={`Rate per ${o.item.unit} of ${o.item.name}`}
                          inputMode="decimal"
                          className="h-8 w-24 text-right tabular-nums"
                          placeholder="0"
                          aria-invalid={!!errors[`outputs.${i}.rate`] || r === null}
                          value={o.rate}
                          onChange={(e) => update(o.key, { rate: e.target.value })}
                        />
                        {errors[`outputs.${i}.rate`] && <p className="text-[0.75rem] text-destructive">{errors[`outputs.${i}.rate`]}</p>}
                      </TD>
                    )}
                    {cost && <TD className="text-right tabular-nums">{q === null || r === null ? "—" : formatAmount(costOf(q, o.rate || "0"))}</TD>}
                    <TD>
                      <Input
                        aria-label={`Note for ${o.item.name}`}
                        className="h-8"
                        maxLength={200}
                        value={o.note}
                        onChange={(e) => update(o.key, { note: e.target.value })}
                      />
                    </TD>
                    <TD>
                      <Button variant="ghost" size="icon-sm" aria-label={`Remove ${o.item.name}`} onClick={() => setOutputs((os) => os.filter((x) => x.key !== o.key))}>
                        <Trash2 />
                      </Button>
                    </TD>
                  </TR>
                );
              })}
            </tbody>
          </Table>
        </div>
      )}
      <div className={outputs.length > 0 ? "border-t bg-muted/30 p-2" : "bg-muted/30 p-2"}>
        <Lookup<ItemRef>
          module="manufacturing"
          id={id}
          ariaLabel="Add a by-product or scrap"
          className="h-9 text-[0.8125rem]"
          placeholder={outputs.length >= 20 ? "Up to 20 by-products" : "Search goods to add a by-product or scrap (optional)…"}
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
            if (outputs.length >= 20) return;
            if (exclude.has(it.id)) {
              toast.info("The item being made and its components cannot be by-products.");
              return;
            }
            const existing = outputs.findIndex((o) => o.item.id === it.id);
            if (existing >= 0) {
              toast.info(`${it.name} is already on line ${existing + 1}.`);
              return;
            }
            setOutputs((os) => [...os, { key: newKey(), item: it, qty: "", rate: cost ? it.rate : "", note: "" }]);
          }}
        />
        {errors.outputs && <p className="px-1 pt-1 text-[0.75rem] text-destructive">{errors.outputs}</p>}
      </div>
    </div>
  );
}
