"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { useMasters, useMastersCall, type Product, type ProductChoices } from "@/lib/masters";
import { Button } from "@/components/ui/button";
import { FormDialog, Select } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { Loaded, fieldErrors } from "@/components/admin/shared";

/*
 * Duet D2.4: a group product's stock settings and its manufacturers with their packs. Allow Negative
 * Stock and Allow Loose Sale are saved through the stock contract's own endpoints, which check the
 * company and branch gates and loose stock; Manufacturer Required is the Duet switch. A new product
 * starts at No for all three, and each change takes a reason.
 */

type Maker = {
  manufacturer: { id: string; code: string; name: string; active: boolean };
  active: boolean;
  packs: { id: string; code: string; name: string; quantity: string; unit: string; active: boolean }[];
};
type MakersResponse = { manufacturers: Maker[]; manufacturerRequired: boolean; unit: string; canEdit: boolean };

export function ProductStockDialog({ product, canEdit, onClose }: { product: Product; canEdit: boolean; onClose: () => void }) {
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={`Stock settings of ${product.code}`} className="max-w-2xl"
      description="These settings apply in every company of the group." footer={<Button variant="ghost" onClick={onClose}>Close</Button>}>
      <div className="space-y-5">
        <Switches product={product} canEdit={canEdit} />
        {product.kind === "goods" && <Makers product={product} canEdit={canEdit} />}
      </div>
    </FormDialog>
  );
}

const SWITCHES: { key: "allowNegativeStock" | "allowLooseSale" | "manufacturerRequired"; label: string; on: string; off: string }[] = [
  { key: "allowNegativeStock", label: "Allow Negative Stock", on: "Bills may go below zero only where the company and the branch allow it too.", off: "Bills sell only the stock that is there." },
  { key: "allowLooseSale", label: "Allow Loose Sale", on: "Loose quantity can be sold by opening real packs.", off: "Only whole packs are sold. Turning it off needs zero loose stock everywhere." },
  { key: "manufacturerRequired", label: "Manufacturer Required", on: "Every stock line names the actual manufacturer.", off: "The manufacturer is optional; lines without one share an unnamed stock." },
];

function Switches({ product, canEdit }: { product: Product; canEdit: boolean }) {
  const { call, refresh } = useMastersCall();
  const [want, setWant] = useState({ allowNegativeStock: !!product.allowNegativeStock, allowLooseSale: !!product.allowLooseSale, manufacturerRequired: !!product.manufacturerRequired });
  const [reason, setReason] = useState("");
  const dirty = SWITCHES.some((s) => want[s.key] !== !!product[s.key]);
  const save = useMutation({
    // Each switch goes to its own endpoint, so the stock contract's checks always run.
    mutationFn: async () => {
      if (want.allowNegativeStock !== !!product.allowNegativeStock) await call(`products/${product.id}/negative-stock`, "PUT", { allowNegativeStock: want.allowNegativeStock, reason });
      if (want.allowLooseSale !== !!product.allowLooseSale) await call(`products/${product.id}/loose-sale`, "PUT", { allowLooseSale: want.allowLooseSale, reason });
      if (want.manufacturerRequired !== !!product.manufacturerRequired) await call(`products/${product.id}/manufacturer-required`, "PUT", { manufacturerRequired: want.manufacturerRequired, reason });
    },
    onSuccess: () => { toast.success(`${product.code} stock settings saved.`); setReason(""); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <Card className="space-y-3 p-3">
      {SWITCHES.map((s) => (
        <label key={s.key} className="flex items-start gap-2 text-sm">
          <input type="checkbox" className="mt-1" aria-label={s.label} disabled={!canEdit || product.kind === "service"} checked={want[s.key]}
            onChange={(e) => setWant({ ...want, [s.key]: e.target.checked })} />
          <span>
            <span className="font-medium">{s.label}</span> <Badge tone={want[s.key] ? "warning" : "neutral"}>{want[s.key] ? "Yes" : "No"}</Badge>
            <span className="block text-[0.8125rem] text-muted-foreground">{want[s.key] ? s.on : s.off}</span>
            {fe[s.key] && <span className="block text-[0.8125rem] text-destructive">{fe[s.key]}</span>}
          </span>
        </label>
      ))}
      {canEdit && dirty && (
        <div className="flex items-end gap-2">
          <div className="flex-1"><Field label="Reason" htmlFor="ps-reason" error={fe.reason}>
            <Input id="ps-reason" value={reason} maxLength={200} onChange={(e) => setReason(e.target.value)} />
          </Field></div>
          <Button loading={save.isPending} onClick={() => save.mutate()}>Save settings</Button>
        </div>
      )}
    </Card>
  );
}

function Makers({ product, canEdit }: { product: Product; canEdit: boolean }) {
  const q = useMasters<MakersResponse>(`products/${product.id}/manufacturers`);
  const choices = useMasters<ProductChoices>("products/choices", canEdit);
  return (
    <Loaded query={q}>
      {(d) => <MakerEditor product={product} data={d} choices={choices.data} canEdit={canEdit && d.canEdit} />}
    </Loaded>
  );
}

function MakerEditor({ product, data, choices, canEdit }: { product: Product; data: MakersResponse; choices?: ProductChoices; canEdit: boolean }) {
  const { call, refresh } = useMastersCall();
  const [rows, setRows] = useState(() => data.manufacturers.filter((m) => m.active).map((m) => ({ manufacturerId: m.manufacturer.id, packingSizeIds: m.packs.map((p) => p.id) })));
  const [adding, setAdding] = useState("");
  const save = useMutation({
    mutationFn: () => call(`products/${product.id}/manufacturers`, "PUT", { manufacturers: rows }),
    onSuccess: () => { toast.success(`${product.code} manufacturers saved.`); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  const nameOf = (id: string) => choices?.manufacturers.find((m) => m.id === id) ?? data.manufacturers.find((m) => m.manufacturer.id === id)?.manufacturer;
  const packs = choices?.packingSizes ?? [];
  const inactive = data.manufacturers.filter((m) => !m.active);
  return (
    <div className="space-y-3">
      <h3 className="text-sm font-medium">Manufacturers and their packs</h3>
      {!data.unit && <Alert tone="info">Confirm the base unit first, so packs can be checked against it.</Alert>}
      {rows.length === 0 && <p className="text-sm text-muted-foreground">No manufacturer named.</p>}
      {rows.map((r, i) => (
        <Card key={r.manufacturerId} className="space-y-2 p-3 text-sm" data-maker={nameOf(r.manufacturerId)?.code}>
          <div className="flex items-center justify-between">
            <span className="font-medium">{nameOf(r.manufacturerId)?.code} · {nameOf(r.manufacturerId)?.name}</span>
            {canEdit && <Button variant="ghost" size="sm" onClick={() => setRows(rows.filter((_, j) => j !== i))}>Remove</Button>}
          </div>
          {fe[`manufacturers.${i}`] && <p className="text-[0.8125rem] text-destructive">{fe[`manufacturers.${i}`]}</p>}
          <div className="flex flex-wrap gap-3">
            {(canEdit ? packs : packs.filter((p) => r.packingSizeIds.includes(p.id))).map((p) => (
              <label key={p.id} className="flex items-center gap-1">
                <input type="checkbox" disabled={!canEdit} checked={r.packingSizeIds.includes(p.id)}
                  onChange={(e) => setRows(rows.map((x, j) => j !== i ? x : { ...x, packingSizeIds: e.target.checked ? [...x.packingSizeIds, p.id] : x.packingSizeIds.filter((y) => y !== p.id) }))} />
                {p.code}
              </label>
            ))}
            {!canEdit && data.manufacturers.find((m) => m.manufacturer.id === r.manufacturerId)?.packs.map((p) => <Badge key={p.id} tone="neutral">{p.code}</Badge>)}
          </div>
        </Card>
      ))}
      {canEdit && (
        <div className="flex items-end gap-2">
          <div className="flex-1"><Field label="Add manufacturer" htmlFor="pm-add-maker">
            <Select id="pm-add-maker" value={adding} onChange={(e) => setAdding(e.target.value)}>
              <option value="">Choose</option>
              {(choices?.manufacturers ?? []).filter((m) => !rows.some((r) => r.manufacturerId === m.id)).map((m) => <option key={m.id} value={m.id}>{m.code} · {m.name}</option>)}
            </Select>
          </Field></div>
          <Button variant="ghost" disabled={!adding} onClick={() => { setRows([...rows, { manufacturerId: adding, packingSizeIds: [] }]); setAdding(""); }}>Add</Button>
          <Button loading={save.isPending} onClick={() => save.mutate()}>Save manufacturers</Button>
        </div>
      )}
      {inactive.length > 0 && (
        <p className="text-[0.8125rem] text-muted-foreground">No longer offered: {inactive.map((m) => m.manufacturer.code).join(", ")}. Past stock and documents keep their name.</p>
      )}
    </div>
  );
}
