"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Boxes, Building2, Info, Pencil, Plus, RotateCw, Trash2, UserRound } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, errorMessage } from "@/lib/api";
import { can } from "@/lib/permissions";
import {
  amountInWords,
  computeLineOn,
  computeTotals,
  taxLabel,
  usesGST,
  withTaxHeading,
  formatAmount,
  formatFixed,
  parseFixed,
  trimZeros,
  useSales,
  useSalesCall,
  type Customer,
  type Invoice,
  type InvoiceOptions,
  type ItemOption,
  type LineAmounts,
} from "@/lib/sales";
import { MakerSelect, StockPicker, type Picked } from "@/components/stockpick/stock-picker";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Select, Switch, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Dialog, DialogContent } from "@/components/ui/overlay";
import { Field, Input, Label } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { ENTRY_TEXT, useEntryContext, useKeepOpen } from "@/lib/form-context";
import { formYearDates } from "@/lib/fiscal-year";
import { useTrackedChanges } from "@/lib/unsaved";
import { PageHeader } from "@/components/shell/page-header";
import { CustomerDialog, type PickedCustomer } from "./customers";
import { KeepOpen } from "@/components/documents/shared";
import { RequestIdentityAlert } from "@/components/documents/request-identity-alert";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";
import { labelOf, liveFields, shows } from "@/lib/fields";
import { altFromBase, baseFromAlt } from "@/lib/alt-unit";
import { OrderedFields } from "@/components/documents/ordered-fields";
import { addDays, fieldErrors, formError, Loaded, Lookup, SalesPage } from "./shared";

/** Duet D2.5: what a posted delivery challan still has to bill (GET .../billable). */
type BillableChallan = {
  id: string; number: string | null; status: string; branchId: string; customerId: string; customerCode: string; customerName: string; challanDate: string; canBill: boolean;
  lines: { lineNo: number; itemId: string | null; itemCode: string; itemName: string; unit: string; godownId: string | null; manufacturerId: string | null; packId: string | null; quantity: string; billed: string; inDrafts: string; remaining: string }[];
};
type ChallanSeed = { id: string; number: string | null; branchId: string; customer: PickedCustomer; lines: LineDraft[] };

/** Loads a challan's remaining lines as invoice lines, with the customer and item details the form needs. */
function useChallanSeed(challanId: string | undefined) {
  const { companyId } = useCompany();
  return useQuery({
    queryKey: ["challan-seed", companyId, challanId],
    enabled: !!challanId,
    staleTime: Infinity,
    queryFn: async ({ signal }): Promise<ChallanSeed> => {
      const c = await api<BillableChallan>(`/c/${companyId}/sales/delivery-challans/${challanId}/billable`, { signal });
      if (!c.canBill) throw new Error(c.status === "posted" ? "Every line of this delivery challan is already billed." : "Only an approved delivery challan can be billed.");
      const found = await api<{ items: Customer[] }>(`/c/${companyId}/sales/invoices/customers?q=${encodeURIComponent(c.customerCode)}`, { signal });
      const cu = found.items.find((x) => x.id === c.customerId);
      if (!cu) throw new Error("The challan's customer cannot be billed here.");
      const lines: LineDraft[] = [];
      for (const l of c.lines) {
        if (!l.itemId || l.remaining === "0") continue;
        const items = await api<{ items: ItemOption[] }>(`/c/${companyId}/sales/invoices/items?q=${encodeURIComponent(l.itemCode)}`, { signal });
        const it = items.items.find((x) => x.id === l.itemId);
        if (!it) throw new Error(`${l.itemName} cannot be billed here.`);
        lines.push({ ...blankLine(), itemId: it.id, description: it.name, hsn: it.hsn, unit: it.unit, rate: it.rate, gstRate: it.gstRate,
          quantity: l.remaining, altUnit: it.altUnit ?? "", altFactor: it.altFactor ?? "", masterAltUnit: it.altUnit ?? "", masterAltFactor: it.altFactor ?? "", altQty: altFromBase(l.remaining, it.altFactor ?? "") ?? "",
          challanLineNo: l.lineNo, godownId: l.godownId, manufacturerId: l.manufacturerId, packId: l.packId,
          makerLocked: !!l.manufacturerId });
      }
      return { id: c.id, number: c.number, branchId: c.branchId, customer: { ...cu, creditDays: cu.creditDays }, lines };
    },
  });
}

/** New invoice, or a draft to edit. A new invoice may start from a posted delivery challan. */
export function InvoiceFormView({ invoiceId, challanId }: { invoiceId?: string; challanId?: string }) {
  const { perms, href } = useCompany();
  const seed = useChallanSeed(invoiceId ? undefined : challanId);
  // The form keeps its own branch, so nothing here follows the working branch: changing it in the
  // top bar never reloads, unmounts or replaces an open entry (docs/OPERATIONAL_VIEWS.md).
  const invoice = useSales<Invoice>(`invoices/${invoiceId}`, { enabled: !!invoiceId, anyBranch: true });
  const canStart = useKeepOpen(invoiceId ? true : can(perms, "sales.invoice", "CREATE"));
  const options = useSales<InvoiceOptions>("invoices/options", { enabled: canStart, anyBranch: true });
  const title = invoiceId ? "Edit draft invoice" : "New sales invoice";

  return (
    <SalesPage resource="sales.invoice" title={title} bare entry>
      <PageHeader
        title={title}
        crumbs={[
          { label: "Sales" },
          { label: "Sales invoices", href: href("sales/invoices") },
          ...(invoiceId ? [{ label: "Draft", href: href(`sales/invoices/${invoiceId}`) }, { label: "Edit" }] : [{ label: "New" }]),
        ]}
      />
      {!canStart ? (
        <Alert tone="error" title="You cannot create invoices here">
          Your roles do not include creating sales invoices at any branch of this company.
        </Alert>
      ) : invoiceId ? (
        <Loaded query={invoice} rows={8}>
          {(inv) => (
            <KeepOpen
              open={inv.can.edit}
              closed={
                <Alert tone="error" title="This invoice cannot be edited">
                  {inv.status === "draft" ? "Your roles do not include editing invoices at " + inv.branch.name + "." : "Only drafts can be edited."}{" "}
                  <Link href={href(`sales/invoices/${inv.id}`)} className="text-primary hover:underline">
                    Open the invoice
                  </Link>
                </Alert>
              }
            >
              <Loaded query={options} rows={8}>
                {(o) => <InvoiceForm key={inv.version} options={o} invoice={inv} onReload={() => invoice.refetch()} />}
              </Loaded>
            </KeepOpen>
          )}
        </Loaded>
      ) : challanId ? (
        seed.isError ? (
          <Alert tone="error" title="This challan cannot be billed">{seed.error instanceof ApiError ? errorMessage(seed.error) : (seed.error as Error).message}</Alert>
        ) : (
          <Loaded query={options} rows={8}>
            {(o) => (seed.data ? <InvoiceForm options={o} seed={seed.data} /> : <p className="text-sm text-muted-foreground">Loading the challan…</p>)}
          </Loaded>
        )
      ) : (
        <Loaded query={options} rows={8}>
          {(o) => <InvoiceForm options={o} />}
        </Loaded>
      )}
    </SalesPage>
  );
}

type LineDraft = {
  key: string;
  itemId: string | null;
  description: string;
  hsn: string;
  quantity: string;
  unit: string;
  altQty: string;
  altUnit: string;
  altFactor: string;
  masterAltUnit: string;
  masterAltFactor: string;
  rate: string;
  discountPct: string;
  gstRate: string;
  // Duet D2.5 and D2.4: kept as the server returns them, so a save after reopening keeps them.
  challanLineNo: number | null;
  godownId: string | null;
  godownName: string;
  manufacturerId: string | null;
  packId: string | null;
  /** The challan line named its manufacturer and pack: the invoice line must keep them. */
  makerLocked?: boolean;
  /** Which quantity the user typed. The other quantity stays calculated and disabled. */
  qtyFrom?: "qty" | "alt";
};

let lineSeq = 0;
const newKey = () => `l${++lineSeq}`;
const blankLine = (): LineDraft => ({
  key: newKey(), itemId: null, description: "", hsn: "", quantity: "1", unit: "", altQty: "", altUnit: "", altFactor: "", masterAltUnit: "", masterAltFactor: "", rate: "", discountPct: "", gstRate: "",
  challanLineNo: null, godownId: null, godownName: "", manufacturerId: null, packId: null, qtyFrom: "qty",
});

const FORM_FIELDS = ["branchId", "businessTypeId", "customerId", "invoiceDate", "dueDate", "placeOfSupply", "reference", "notes", "lines"];

function InvoiceForm({ options, invoice, onReload, seed }: { options: InvoiceOptions; invoice?: Invoice; onReload?: () => void; seed?: ChallanSeed }) {
  const { perms, href, company, companyId, me } = useCompany();
  const router = useRouter();
  const { call, refresh } = useSalesCall({ anyBranch: true });
  const entry = useEntryContext(options, invoice ? { ...invoice, linked: invoice.linked } : undefined, "sales.invoice");
  const { branches, branchId, setBranchId, typeId, setTypeId } = entry;
  const [customer, setCustomer] = useState<PickedCustomer | null>(
    invoice ? { ...invoice.customer, id: invoice.customerId, creditDays: 0 } : seed ? seed.customer : null,
  );
  const challanId = invoice ? invoice.challanId : seed?.id ?? null;
  // A new invoice from a challan is issued by the challan's branch.
  const [branchSeeded, setBranchSeeded] = useState(false);
  if (seed && !branchSeeded) {
    setBranchSeeded(true);
    if (branchId !== seed.branchId) setBranchId(seed.branchId);
  }
  const yearDates = formYearDates(companyId, options.today, company.fiscalYearStart);
  const [invoiceDate, setInvoiceDate] = useState(invoice?.invoiceDate ?? yearDates.max);
  const [dueDate, setDueDate] = useState(invoice?.dueDate ?? options.today);
  const [dueTouched, setDueTouched] = useState(!!invoice);
  const [pos, setPos] = useState(invoice?.placeOfSupply ?? seed?.customer.stateCode ?? "");
  const [reference, setReference] = useState(invoice?.reference ?? "");
  const [notes, setNotes] = useState(invoice?.notes ?? "");
  const [lineMode, setLineMode] = useState<"card" | "rows">(() => loadInvoiceLineMode(me.user.id));
  const [lines, setLines] = useState<LineDraft[]>(() =>
    invoice
      ? invoice.lines.map((l) => ({
          key: newKey(), itemId: l.itemId, description: l.description, hsn: l.hsn, quantity: trimZeros(l.quantity), unit: l.unit,
          altUnit: l.altUnit ?? "", altFactor: l.altFactor ?? "", masterAltUnit: l.altUnit ?? "", masterAltFactor: l.altFactor ?? "", altQty: altFromBase(trimZeros(l.quantity), l.altFactor ?? "") ?? "",
          rate: l.rate, discountPct: shownDiscount(l.discountPct) === "—" ? "" : trimZeros(l.discountPct), gstRate: l.gstRate,
          challanLineNo: l.challanLineNo ?? null, godownId: l.godownId ?? null, godownName: "", manufacturerId: l.manufacturerId ?? null, packId: l.packId ?? null,
        }))
      : seed
        ? seed.lines
        : loadInvoiceLineMode(me.user.id) === "rows" ? [blankLine()] : [],
  );
  const [lineDraft, setLineDraft] = useState<LineDraft>(blankLine);
  const [editing, setEditing] = useState<{ key: string; index: number } | null>(null);
  const [dispatchOpen, setDispatchOpen] = useState(false);
  const [dispatchHover, setDispatchHover] = useState(false);
  const [gatePass, setGatePass] = useState(blankGatePass);
  const [infoCharges, setInfoCharges] = useState(blankInfoCharges);
  const [addTax, setAddTax] = useState(() => !invoice || invoice.lines.some((l) => (parseFixed(l.gstRate, 2) ?? BigInt(0)) > BigInt(0)));
  const [taxEdit, setTaxEdit] = useState<TaxEdit | null>(null);
  const [entryError, setEntryError] = useState("");
  const identity = useRequestIdentity();
  const [newCustomer, setNewCustomer] = useState(false);

  const branch = options.branches.find((b) => b.id === branchId);
  const intra = !!branch?.stateCode && pos === branch.stateCode;
  const amounts = useMemo(
    () =>
      lines.map((l): LineAmounts | null => {
        const qty = parseFixed(l.quantity, 3), rate = rateMoney(l.rate), disc = parseFixed(l.discountPct || "0", 2), gst = parseFixed(l.gstRate, 2);
        if (qty === null || rate === null || disc === null || gst === null || disc > BigInt(10000)) return null;
        return computeLineOn(invoiceDate, qty, rate, disc, addTax ? gst : BigInt(0), intra);
      }),
    [lines, intra, invoiceDate, addTax],
  );
  const totals = computeTotals(amounts.filter((a): a is LineAmounts => a !== null));
  const taxedAmounts = useMemo(
    () =>
      lines.map((l): LineAmounts | null => {
        const qty = parseFixed(l.quantity, 3), rate = rateMoney(l.rate), disc = parseFixed(l.discountPct || "0", 2), gst = parseFixed(l.gstRate, 2);
        if (qty === null || rate === null || disc === null || gst === null || disc > BigInt(10000)) return null;
        return computeLineOn(invoiceDate, qty, rate, disc, gst, intra);
      }),
    [lines, intra, invoiceDate],
  );
  const untaxedAmounts = useMemo(
    () =>
      lines.map((l): LineAmounts | null => {
        const qty = parseFixed(l.quantity, 3), rate = rateMoney(l.rate), disc = parseFixed(l.discountPct || "0", 2), gst = parseFixed(l.gstRate, 2);
        if (qty === null || rate === null || disc === null || gst === null || disc > BigInt(10000)) return null;
        return computeLineOn(invoiceDate, qty, rate, disc, BigInt(0), intra);
      }),
    [lines, intra, invoiceDate],
  );
  const taxedTotals = computeTotals(taxedAmounts.filter((a): a is LineAmounts => a !== null));
  const taxOn = taxView(taxedTotals);
  const taxOff = taxView(computeTotals(untaxedAmounts.filter((a): a is LineAmounts => a !== null)));
  const shownTotals = addTax && taxEdit ? editedTotals(totals.subtotal, taxEdit) : totals;
  const canApprove = !!branchId && can(perms, "sales.invoice", "APPROVE", branchId);
  const canAddCustomer = can(perms, "sales.customer", "CREATE");
  const godownStock = useQuery({
    queryKey: ["godown-stock", companyId, branchId, invoiceDate],
    queryFn: ({ signal }) => api<{ rows: { itemId: string; godownId: string | null; godownCode: string | null; quantity: string; unassigned: boolean }[] }>(
      `/c/${companyId}/inventory/godown-stock?branch=${branchId}&asOf=${invoiceDate}`,
      { signal },
    ),
    enabled: !!branchId && !!customer,
  });
  const godownNames = useQuery({
    queryKey: ["godowns", companyId, branchId],
    queryFn: ({ signal }) => api<{ godowns: { id: string; code: string; name: string; active: boolean }[] }>(`/c/${companyId}/places/godowns?branch=${branchId}`, { signal }),
    enabled: !!branchId && !!customer,
  });
  const choicesFor = (itemId: string | null) => {
    const itemStock = (godownStock.data?.rows ?? []).filter((r) => r.itemId === itemId);
    return {
      goodsItem: itemStock.length > 0,
      choices: itemStock
        .filter((r) => Number(r.quantity) > 0)
        .map((r) => {
          const named = godownNames.data?.godowns.find((g) => g.id === r.godownId);
          return {
            id: r.godownId ?? "unassigned",
            godownId: r.godownId,
            label: r.unassigned || !r.godownId ? "Not placed" : (named?.name ?? r.godownCode ?? "Godown"),
            quantity: r.quantity,
          };
        }),
    };
  };
  const { goodsItem, choices: godownChoices } = choicesFor(lineDraft.itemId);
  const onlyGodown = godownChoices[0] ?? null;
  useEffect(() => {
    if (!lineDraft.itemId || lineDraft.godownName || !onlyGodown) return;
    setLineDraft((l) => (l.itemId === lineDraft.itemId && !l.godownName ? { ...l, godownId: onlyGodown.godownId, godownName: onlyGodown.label } : l));
  }, [lineDraft.itemId, lineDraft.godownName, onlyGodown?.id, onlyGodown?.label, onlyGodown?.godownId]);
  useEffect(() => {
    if (lineMode !== "rows" || !godownStock.isSuccess) return;
    setLines((ls) => {
      let changed = false;
      const next = ls.map((l) => {
        if (!l.itemId || l.godownName) return l;
        const only = choicesFor(l.itemId).choices;
        if (only.length === 0) return l;
        changed = true;
        return { ...l, godownId: only[0].godownId, godownName: only[0].label };
      });
      return changed ? next : ls;
    });
  }, [lineMode, godownStock.isSuccess, godownStock.data, godownNames.data, lines]);

  const pickCustomer = (c: PickedCustomer) => {
    setCustomer(c);
    setPos(c.stateCode);
    setEntryError("");
    if (!dueTouched) setDueDate(addDays(invoiceDate, c.creditDays));
  };
  const setLine = (key: string, patch: Partial<LineDraft>) => setLines((ls) => ls.map((l) => (l.key === key ? { ...l, ...patch } : l)));
  const setEntryLine = (patch: Partial<LineDraft>) => setLineDraft((l) => ({ ...l, ...patch }));
  const entryFilled = !!(lineDraft.itemId || lineDraft.description.trim() || lineDraft.hsn || lineDraft.unit || lineDraft.rate || lineDraft.altQty || lineDraft.altUnit || lineDraft.gstRate || lineDraft.quantity !== "1" || (lineDraft.discountPct !== "" && lineDraft.discountPct !== "0"));
  const clearEntry = () => {
    setLineDraft(blankLine());
    setEditing(null);
    setEntryError("");
  };
  const saveEntry = () => {
    if (!customer) {
      setEntryError("Choose a customer first.");
      return;
    }
    if (!branchId) {
      setEntryError("Choose a branch first.");
      return;
    }
    if (!lineDraft.itemId) {
      setEntryError("Choose an item first.");
      return;
    }
    if (godownChoices.length > 0 && !lineDraft.godownName) {
      setEntryError("Choose a godown first.");
      return;
    }
    if (lineDraft.itemId && godownStock.isSuccess && goodsItem && godownChoices.length === 0) {
      setEntryError("This item has no stock in any godown.");
      return;
    }
    if (parseFixed(lineDraft.quantity, 3) === null || parseFixed(lineDraft.quantity, 3) === BigInt(0)) {
      setEntryError("Enter a quantity above 0.");
      return;
    }
    if (lineDraft.rate === "" || rateMoney(lineDraft.rate) === null) {
      setEntryError("Enter a rate.");
      return;
    }
    if (editing) {
      setLines((ls) => {
        const next = [...ls];
        next.splice(Math.min(editing.index, next.length), 0, { ...lineDraft, key: editing.key });
        return next;
      });
      clearEntry();
      return;
    }
    if (lines.length >= 200) {
      setEntryError("An invoice can have up to 200 lines.");
      return;
    }
    setLines((ls) => [...ls, { ...lineDraft, key: newKey() }]);
    clearEntry();
  };
  const lineFilled = (l: LineDraft) => !!(l.itemId || l.description.trim() || l.rate || l.altQty);
  const [modeFlip, setModeFlip] = useState(false);
  const isServiceItem = (it: ItemOption) => it.kind === "service" || (!it.kind && it.hsn.startsWith("99"));
  const itemLookupState = (it: ItemOption, query: string): "show" | "hide" | "disable" => {
    if (isServiceItem(it) || godownStock.isError) return "show";
    const stocked = godownStock.isSuccess && (godownStock.data?.rows ?? []).some((r) => r.itemId === it.id && Number(r.quantity) > 0);
    if (stocked) return "show";
    return query ? "disable" : "hide";
  };
  const flipLineMode = () => {
    setEntryError("");
    if (lineMode === "card") {
      setLines((ls) => {
        const next = editing ? (() => {
          const copy = [...ls];
          copy.splice(Math.min(editing.index, copy.length), 0, { ...lineDraft, key: editing.key });
          return copy;
        })() : lineFilled(lineDraft) ? [...ls, { ...lineDraft, key: newKey() }] : ls;
        return next.length ? next : [blankLine()];
      });
      setLineDraft(blankLine());
      setEditing(null);
      setLineMode("rows");
      saveInvoiceLineMode(me.user.id, "rows");
      return;
    }
    setLines((ls) => ls.filter(lineFilled));
    setLineDraft(blankLine());
    setEditing(null);
    setLineMode("card");
    saveInvoiceLineMode(me.user.id, "card");
  };
  const addRow = (index: number) => {
    const row = lines[index];
    if (!customer) {
      setEntryError("Choose a customer first.");
      return;
    }
    if (!branchId) {
      setEntryError("Choose a branch first.");
      return;
    }
    if (!row.itemId) {
      setEntryError("Choose an item first.");
      return;
    }
    const stock = choicesFor(row.itemId);
    if (stock.choices.length > 0 && !row.godownName) {
      setEntryError("Choose a godown first.");
      return;
    }
    if (godownStock.isSuccess && stock.goodsItem && stock.choices.length === 0) {
      setEntryError("This item has no stock in any godown.");
      return;
    }
    if (parseFixed(row.quantity, 3) === null || parseFixed(row.quantity, 3) === BigInt(0)) {
      setEntryError("Enter a quantity above 0.");
      return;
    }
    if (row.rate === "" || rateMoney(row.rate) === null) {
      setEntryError("Enter a rate.");
      return;
    }
    if (lines.length >= 200) {
      setEntryError("An invoice can have up to 200 lines.");
      return;
    }
    setEntryError("");
    setLines((ls) => [...ls, blankLine()]);
  };
  const editLine = (key: string) => {
    if (!editing && entryFilled) {
      setEntryError("Add the line first.");
      return;
    }
    const restored = editing
      ? (() => {
          const next = [...lines];
          next.splice(Math.min(editing.index, next.length), 0, { ...lineDraft, key: editing.key });
          return next;
        })()
      : lines;
    const at = restored.findIndex((x) => x.key === key);
    if (at < 0) return;
    setLineDraft({ ...restored[at] });
    setEditing({ key, index: at });
    setLines(restored.filter((x) => x.key !== key));
    setEntryError("");
  };
  const deleteLine = (key: string, index: number) => {
    setLines((ls) => ls.filter((x) => x.key !== key));
    if (editing && index < editing.index) setEditing({ ...editing, index: editing.index - 1 });
  };
  // Duet D2.4: pick an item from the branch's stock on the invoice date (Cursor's product-stock read).
  const [picking, setPicking] = useState(false);
  const addPicked = async (p: Picked) => {
    try {
      const found = await api<{ items: ItemOption[] }>(`/c/${companyId}/sales/invoices/items?q=${encodeURIComponent(p.row.itemCode)}`);
      const it = found.items.find((x) => x.id === p.row.itemId);
      if (!it) throw new Error("This item cannot be billed here.");
      const picked = { ...blankLine(), itemId: it.id, description: p.note ? `${it.name} (${p.note})` : it.name, hsn: it.hsn, unit: it.unit, rate: it.rate, gstRate: it.gstRate, quantity: p.quantity,
        altUnit: it.altUnit ?? "", altFactor: it.altFactor ?? "", masterAltUnit: it.altUnit ?? "", masterAltFactor: it.altFactor ?? "", altQty: altFromBase(p.quantity, it.altFactor ?? "") ?? "",
        manufacturerId: p.manufacturerId, packId: p.packId, godownId: p.godownId ?? null, godownName: p.godownName ?? "" };
      if (lineMode === "rows") {
        setLines((ls) => {
          const blankAt = ls.findIndex((l) => !lineFilled(l));
          if (blankAt >= 0) return ls.map((l, i) => (i === blankAt ? { ...picked, key: l.key } : l));
          return [...ls, picked];
        });
      } else setLineDraft(picked);
      setEntryError("");
      setPicking(false);
    } catch (e) {
      toast.error(e instanceof Error && !(e instanceof ApiError) ? e.message : errorMessage(e));
    }
  };

  // What would be saved: sent on save, and compared to find unsaved work.
  const body = {
    branchId: branchId || null,
    businessTypeId: typeId || null,
    customerId: customer?.id ?? null,
    invoiceDate,
    dueDate,
    placeOfSupply: pos,
    reference,
    notes,
    version: invoice?.version ?? 0,
    challanId,
    lines: (lineMode === "rows" ? lines.filter(lineFilled) : lines).map((l) => ({
      itemId: l.itemId, description: l.description, hsn: l.hsn, quantity: l.quantity, unit: l.unit, rate: rateText(l.rate), discountPct: l.discountPct || "0", gstRate: addTax ? l.gstRate : "0",
      challanLineNo: l.challanLineNo, godownId: l.godownId, manufacturerId: l.manufacturerId, packId: l.packId,
    })),
    lineDraft: challanId || lineMode === "rows" || !entryFilled ? null : { itemId: lineDraft.itemId, description: lineDraft.description, hsn: lineDraft.hsn, quantity: lineDraft.quantity, unit: lineDraft.unit, rate: rateText(lineDraft.rate), discountPct: lineDraft.discountPct, gstRate: addTax ? lineDraft.gstRate : "0", altQty: lineDraft.altQty, altUnit: lineDraft.altUnit },
  };

  const save = useMutation({
    mutationFn: async (approve: boolean) => {
      assertRequestIdentity(!invoice, identity.key);
      const { id } = invoice
        ? await call<{ id: string }>(`invoices/${invoice.id}`, "PUT", body)
        : await call<{ id: string }>("invoices", "POST", body, { "Idempotency-Key": identity.key });
      if (!approve) return { id, number: null, approveError: null };
      try {
        const { number } = await call<{ number: string }>(`invoices/${id}/approve`, "POST");
        return { id, number, approveError: null };
      } catch (e) {
        return { id, number: null, approveError: e };
      }
    },
    onSuccess: ({ id, number, approveError }) => {
      refresh();
      if (approveError) toast.error(`Saved as a draft, but not approved: ${errorMessage(approveError)}`);
      else toast.success(number ? `Invoice ${number} approved.` : "Draft saved.");
      router.push(href(`sales/invoices/${id}`));
    },
  });

  const tracked = useTrackedChanges(body, save.isSuccess);
  // Nothing is sent while the branch or type still has to be chosen, or may no longer be used.
  const submit = (approve: boolean) => {
    if (!invoice && !identity.ready) return;
    if (!challanId && lineMode === "card" && entryFilled) {
      setEntryError(editing ? "Update the line first." : "Add the line first.");
      return;
    }
    if (!challanId && lineMode === "rows" && lines.some((l) => lineFilled(l) && l.itemId && !l.rate)) {
      setEntryError("Finish each line first.");
      return;
    }
    if (!entry.blocked && !save.isPending) save.mutate(approve);
  };
  const errors = fieldErrors(save.error);
  const general = formError(save.error, [...FORM_FIELDS, ...Object.keys(errors).filter((k) => k.startsWith("lines."))]);
  const stale = save.error instanceof ApiError && save.error.code === "stale";
  const lineError = (i: number, f: string) => errors[`lines.${i}.${f}`];

  return (
    <form
      {...tracked.formProps}
      className="space-y-6 pb-4"
      onSubmit={(e) => {
        e.preventDefault();
        submit(false);
      }}
      onKeyDown={(e) => {
        // Enter in a field must not save the whole invoice by accident.
        if (e.key === "Enter" && (e.target as HTMLElement).tagName === "INPUT") e.preventDefault();
      }}
    >
      {!invoice && <RequestIdentityAlert error={identity.error} onRetry={identity.retry} />}
      {stale ? (
        <Alert tone="error" title="Someone else saved this invoice after you opened it">
          <p>Reload it to see their changes; what you typed here will be lost.</p>
          <Button type="button" variant="outline" size="sm" className="mt-2" onClick={onReload}>
            <RotateCw />
            Reload
          </Button>
        </Alert>
      ) : (
        general && <Alert tone="error">{general}</Alert>
      )}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)]">
        <Card>
          <CardHeader title="Bill to" />
          <CardBody>
            <OrderedFields
              defs={liveFields("sales-invoices")}
              only={["customer", "placeOfSupply", "reference"]}
              wrapGroup={(group, children) => (group === "billTo" ? <div className="grid gap-4">{children}</div> : <>{children}</>)}
              render={{
                customer: () =>
                  customer ? (
                    <div className="flex items-start justify-between gap-3 rounded-lg border bg-muted/30 p-3">
                      <div className="min-w-0 space-y-1 text-sm">
                        <div className="font-medium">{customer.name}</div>
                        <div className="text-[0.8125rem] text-muted-foreground">
                          {[customer.address.line1, customer.address.line2, customer.address.city, customer.address.postalCode].filter(Boolean).join(", ")}
                        </div>
                        <div className="flex flex-wrap items-center gap-2 pt-1 text-[0.8125rem]">
                          {customer.gstin ? <code>{customer.gstin}</code> : <Badge tone="neutral">Unregistered</Badge>}
                          <span className="text-muted-foreground">{customer.state}</span>
                        </div>
                      </div>
                      {!invoice?.number && (
                        <Button type="button" variant="ghost" size="sm" onClick={() => { setCustomer(null); setPos(""); }}>
                          Change
                        </Button>
                      )}
                    </div>
                  ) : (
                    <Field label={labelOf(liveFields("sales-invoices"), "customer")} htmlFor="inv-customer" error={errors.customerId}>
                      <Lookup<Customer>
                        module="sales"
                        id="inv-customer"
                        autoFocus
                        placeholder="Search by name, code or GSTIN…"
                        path={(q) => `invoices/customers?q=${encodeURIComponent(q)}`}
                        invalid={!!errors.customerId}
                        onPick={pickCustomer}
                        render={(c) => (
                          <>
                            <div className="font-medium">{c.name}</div>
                            <div className="text-[0.75rem] text-muted-foreground">
                              {c.code} · {c.gstin || "Unregistered"} · {c.address.city ? `${c.address.city}, ` : ""}
                              {c.state}
                            </div>
                          </>
                        )}
                        footer={
                          canAddCustomer
                            ? (close) => (
                                <button
                                  type="button"
                                  className="flex w-full items-center gap-2 border-t px-3 py-2 text-left text-sm text-primary hover:bg-hover"
                                  onMouseDown={(e) => e.preventDefault()}
                                  onClick={() => {
                                    close();
                                    setNewCustomer(true);
                                  }}
                                >
                                  <Plus className="size-4" />
                                  Add a new customer
                                </button>
                              )
                            : undefined
                        }
                        empty={<span className="flex items-center gap-2"><UserRound className="size-4" />No active customer matches.</span>}
                      />
                    </Field>
                  ),
                placeOfSupply: () => (
                  <Field
                    label={labelOf(liveFields("sales-invoices"), "placeOfSupply")}
                    htmlFor="inv-pos"
                    error={errors.placeOfSupply}
                    hint={customer?.gstin ? "Fixed by the customer's GSTIN." : "Where the goods or services are delivered."}
                  >
                    <Select id="inv-pos" value={pos} disabled={!customer || !!customer.gstin} aria-invalid={!!errors.placeOfSupply} onChange={(e) => setPos(e.target.value)}>
                      <option value="">—</option>
                      {options.states.map((s) => (
                        <option key={s.code} value={s.code}>
                          {s.code} · {s.name}
                        </option>
                      ))}
                    </Select>
                  </Field>
                ),
                reference: () => (
                  <Field label={labelOf(liveFields("sales-invoices"), "reference")} htmlFor="inv-ref" error={errors.reference} hint="The customer's PO number, for example.">
                    <Input id="inv-ref" maxLength={40} value={reference} aria-invalid={!!errors.reference} onChange={(e) => setReference(e.target.value)} />
                  </Field>
                ),
              }}
            />
          </CardBody>
        </Card>

        <Card>
          <CardHeader title="Invoice" description={invoice?.number ?? "The number is given when the invoice is approved."} />
          <CardBody className="grid gap-4 sm:grid-cols-2">
            <OrderedFields
              defs={liveFields("sales-invoices")}
              only={["branch", "businessType"]}
              render={{
                branch: () => (
                  <Field label={labelOf(liveFields("sales-invoices"), "branch")} htmlFor="inv-branch" error={errors.branchId} hint={entry.branchLocked ? ENTRY_TEXT.locked : undefined}>
                    <Select id="inv-branch" value={branchId} disabled={entry.branchLocked || !!challanId} aria-invalid={!!errors.branchId} onChange={(e) => setBranchId(e.target.value)}>
                      {branches.length === 0 && <option value="">No branch available</option>}
                      {branches.length > 0 && !branchId && <option value="">Choose a branch</option>}
                      {branches.map((b) => (
                        <option key={b.id} value={b.id}>
                          {b.name}
                        </option>
                      ))}
                    </Select>
                  </Field>
                ),
                businessType: () =>
                  entry.showType ? (
                    <Field label={labelOf(liveFields("sales-invoices"), "businessType")} htmlFor="inv-type" error={errors.businessTypeId} hint={entry.typeLocked ? ENTRY_TEXT.locked : undefined}>
                      <Select id="inv-type" value={typeId} disabled={entry.typeLocked} aria-invalid={!!errors.businessTypeId} onChange={(e) => setTypeId(e.target.value)}>
                        {!entry.typeChoices.some((t) => t.id === typeId) && <option value="">{entry.typeLocked ? "" : "Choose a line of business"}</option>}
                        {entry.typeChoices.map((t) => (
                          <option key={t.id} value={t.id}>
                            {t.label}
                          </option>
                        ))}
                      </Select>
                    </Field>
                  ) : (
                    <div className="hidden sm:block" />
                  ),
              }}
            />
            {(entry.notReady || entry.noBranch) && (
              <Alert tone="error" className="sm:col-span-2" title={entry.noBranch ? "No branch available" : "This branch is not set up yet"}>
                {entry.noBranch ? ENTRY_TEXT.noBranch : ENTRY_TEXT.notReady}
              </Alert>
            )}
            {(entry.refused || entry.pendingText) && (
              <Alert tone="error" className="sm:col-span-2" title="Choose the branch for this entry">
                {entry.refused ?? entry.pendingText}
              </Alert>
            )}
            {entry.typeText && (
              <Alert tone="error" className="sm:col-span-2" title="Choose the line of business for this entry">
                {entry.typeText}
              </Alert>
            )}
            {entry.revokedText && (
              <Alert tone="error" className="sm:col-span-2" title="This entry cannot be saved here now">
                {entry.revokedText}
              </Alert>
            )}
            {entry.compatText && (
              <Alert tone="info" className="sm:col-span-2" title="Compatibility mode">
                {entry.compatText}
              </Alert>
            )}
            {entry.differsText && (
              <Alert tone="info" className="sm:col-span-2">
                {entry.differsText}
              </Alert>
            )}
            <OrderedFields
              defs={liveFields("sales-invoices")}
              only={["invoiceDate", "dueDate"]}
              render={{
                invoiceDate: () => (
                  <Field label={labelOf(liveFields("sales-invoices"), "invoiceDate")} htmlFor="inv-date" error={errors.invoiceDate}>
                    <Input
                      id="inv-date"
                      type="date"
                      required
                      min={yearDates.min}
                      max={yearDates.max}
                      value={invoiceDate}
                      aria-invalid={!!errors.invoiceDate}
                      onChange={(e) => {
                        setInvoiceDate(e.target.value);
                        if (!dueTouched && customer) setDueDate(addDays(e.target.value, customer.creditDays));
                        else if (dueDate < e.target.value) setDueDate(e.target.value);
                      }}
                    />
                  </Field>
                ),
                dueDate: () => (
                  <Field
                    label={labelOf(liveFields("sales-invoices"), "dueDate")}
                    htmlFor="inv-due"
                    error={errors.dueDate}
                    hint={!dueTouched && customer?.creditDays ? `${customer.creditDays} days of credit.` : undefined}
                  >
                    <Input
                      id="inv-due"
                      type="date"
                      required
                      min={invoiceDate}
                      value={dueDate}
                      aria-invalid={!!errors.dueDate}
                      onChange={(e) => {
                        setDueDate(e.target.value);
                        setDueTouched(true);
                      }}
                    />
                  </Field>
                ),
              }}
            />
            <div className="sm:col-span-2">
              {!branch?.stateCode ? (
                <Alert tone="error" title="GST cannot be worked out yet">
                  Set the state of {branch?.name ?? "the branch"} in Administration › Branches.
                </Alert>
              ) : (
                <div className="flex flex-wrap items-center gap-2 text-[0.8125rem] text-muted-foreground">
                  <Building2 className="size-4" />
                  Supply from {options.states.find((s) => s.code === branch.stateCode)?.name}
                  {pos && (
                    <Badge tone={intra ? "primary" : "neutral"}>
                      {pos === "96" ? "Export · IGST" : intra ? `Within the state · ${taxLabel(invoiceDate, true)}` : `To another state · ${taxLabel(invoiceDate, false)}`}
                    </Badge>
                  )}
                </div>
              )}
            </div>
          </CardBody>
        </Card>
      </div>

      {!challanId && (
      <Card className="overflow-visible">
        <CardHeader
          title="Lines"
          description={!customer ? "Choose a customer first, so GST can be worked out." : !branchId ? "Choose a branch first, so godown stock can be shown." : "Choose an item, then the godown that holds it. Amounts are before tax; the totals below add it."}
          action={
            <div className="flex gap-2 [perspective:600px]">
              <Button type="button" variant="outline" size="sm" onClick={() => setPicking(true)} disabled={!customer || !branchId || lines.length >= 200}>
                <Boxes />
                Pick from stock
              </Button>
              <Button type="button" variant="outline" size="sm" className={modeFlip ? "animate-mode-flip" : undefined} onClick={() => { setModeFlip(true); flipLineMode(); }} onAnimationEnd={() => setModeFlip(false)} aria-pressed={lineMode === "rows"}>
                <Plus />
                {lineMode === "rows" ? "Add line" : "Data line"}
              </Button>
              <span
                className="inline-flex"
                onMouseEnter={() => { if (!dispatchOpen) setDispatchHover(true); }}
                onMouseLeave={() => setDispatchHover(false)}
              >
                <Button type="button" variant="outline" size="sm" onClick={() => { setDispatchHover(false); setDispatchOpen(true); }}>
                  Dispatch
                </Button>
              </span>
            </div>
          }
        />
        {errors.lines && lines.length === 0 && <p className="px-5 pt-2 text-[0.8125rem] text-destructive">{errors.lines}</p>}
        {entryError && <p className="px-5 pt-2 text-[0.8125rem] text-destructive">{entryError}</p>}
        {picking && branchId && <StockPicker branchId={branchId} asOf={invoiceDate} purpose="sale" onPick={addPicked} onClose={() => setPicking(false)} />}
        {lineMode === "card" && (
        <div className="overflow-x-auto px-2 pb-2 pt-3">
          <table className="w-full min-w-[80rem] text-sm">
            <thead className="text-left text-[0.75rem] text-muted-foreground">
              <tr>
                <th className="w-12 px-2 py-2 font-medium normal-case">Sr.</th>
                <th className="px-2 py-2 font-medium normal-case">Item Or Description</th>
                <th className="w-48 px-2 py-2 text-center font-medium">Warehouse</th>
                <th className="w-40 px-2 py-2 text-center font-medium">Godown</th>
                <th className="w-24 px-2 py-2 text-center font-medium">Qty</th>
                <th className="w-24 px-2 py-2 text-center font-medium">Alt Qty</th>
                <th className="w-28 px-2 py-2 text-center font-medium">Rate</th>
                <th className="w-28 px-2 py-2 text-center font-medium">Taxable</th>
                <th className="w-20 px-2 py-2 text-center font-medium normal-case">Info</th>
                <th className="w-24 px-2 py-2 text-center font-medium normal-case">Action</th>
              </tr>
            </thead>
            <tbody>
              {(() => {
                const l = lineDraft;
                const cell = "h-9 px-2 text-[0.8125rem]";
                const qty = parseFixed(l.quantity, 3), rate = rateMoney(l.rate), disc = parseFixed(l.discountPct || "0", 2), gst = parseFixed(l.gstRate, 2);
                const a = customer && qty !== null && rate !== null && disc !== null && gst !== null && disc <= BigInt(10000) ? computeLineOn(invoiceDate, qty, rate, disc, addTax ? gst : BigInt(0), intra) : null;
                return (
                  <tr key={l.key} className="border-t align-top">
                    <td className="px-2 py-2.5 text-muted-foreground tabular-nums">{editing ? editing.index + 1 : lines.length + 1}</td>
                    <td className="px-2 py-1.5">
                      <Lookup<ItemOption>
                        module="sales"
                        id={`line-${l.key}-desc`}
                        ariaLabel="New line description"
                        className={cell}
                        placeholder={!customer ? "Choose a customer first" : !branchId ? "Choose a branch first" : "Search items"}
                        disabled={!customer || !branchId}
                        value={l.description}
                        onValueChange={(v) => setEntryLine({ description: v, itemId: null, godownId: null, godownName: "", hsn: "", unit: "", rate: "", gstRate: "", altUnit: "", altFactor: "", altQty: "" })}
                        path={(q) => `invoices/items?q=${encodeURIComponent(q)}`}
                        itemState={itemLookupState}
                        onPick={(it) => {
                          setEntryError("");
                          setEntryLine({ itemId: it.id, description: it.name, hsn: it.hsn, unit: it.unit, rate: it.rate, gstRate: it.gstRate,
                            altUnit: it.altUnit ?? "", altFactor: it.altFactor ?? "", masterAltUnit: it.altUnit ?? "", masterAltFactor: it.altFactor ?? "", altQty: altFromBase(l.quantity, it.altFactor ?? "") ?? "",
                            manufacturerId: null, packId: null, godownId: null, godownName: "" });
                        }}
                        render={(it) => (
                          <>
                            <div className="font-medium">{it.name}</div>
                            <div className="text-[0.75rem] text-muted-foreground">
                              {it.code} · {isServiceItem(it) ? "SAC" : "HSN"} {it.hsn} · ₹{formatAmount(it.rate)} per {it.unit} · GST {trimZeros(it.gstRate)}%
                              {!isServiceItem(it) && godownStock.isSuccess && !(godownStock.data?.rows ?? []).some((r) => r.itemId === it.id && Number(r.quantity) > 0) ? " · No godown stock" : ""}
                            </div>
                          </>
                        )}
                      />
                      {l.itemId && (
                        <MakerSelect itemId={l.itemId} maker={l.manufacturerId} pack={l.packId} locked={false} label="New line"
                          onChange={(maker, pack) => setEntryLine({ manufacturerId: maker, packId: pack })} />
                      )}
                    </td>
                    <WarehouseCell label="New line warehouse" name={branch?.name ?? ""} />
                    <GodownCell
                      label="New line godown"
                      name={l.godownName}
                      note={!l.itemId ? "" : godownStock.isError ? "Godown stock could not be read." : godownStock.isFetching && godownChoices.length === 0 ? "Checking godown stock…" : goodsItem && godownChoices.length === 0 ? "This item has no stock in any godown." : ""}
                    />
                    <QtyAltFields
                      line={l}
                      cell={cell}
                      qtyLabel="New line quantity"
                      altLabel="New line alternate quantity"
                      onChange={setEntryLine}
                    />
                    <td className="px-2 py-1.5">
                      <Input
                        aria-label="New line rate"
                        className={cn(cell, "text-right tabular-nums")}
                        inputMode="decimal"
                        placeholder="0.00"
                        value={l.rate}
                        onChange={(e) => setEntryLine({ rate: e.target.value })}
                        onBlur={() => {
                          const v = parseFixed(l.rate, 2);
                          if (v !== null) setEntryLine({ rate: formatFixed(v, 2) });
                        }}
                      />
                    </td>
                    <TaxableCell
                      label="New line taxable"
                      cell={cell}
                      line={l}
                      shown={a ? formatFixed(a.taxable, 2) : ""}
                      onRate={(rate) => setEntryLine({ rate })}
                    />
                    <td className="px-2 py-1.5 text-right"><LineTaxInfo amounts={a} withTax={withTaxHeading(invoiceDate)} discount={l.discountPct} onDiscount={(discountPct) => setEntryLine({ discountPct })} line={withInfoCharges(infoLine(l, branch?.name ?? "", a, invoiceDate, intra, totals), infoCharges)} charges={infoCharges} onCharges={setInfoCharges} addTax={addTax} onAddTax={setAddTax} taxOn={taxOn} taxOff={taxOff} taxEdit={taxEdit} onTaxEdit={setTaxEdit} calc={infoCalc(l, a, totals, invoiceDate, intra, false)} /></td>
                    <td className="px-2 py-1.5 text-right">
                      <Button type="button" size="sm" className="ml-auto h-9" onClick={saveEntry}>{editing ? "Update" : "Add"}</Button>
                    </td>
                  </tr>
                );
              })()}
            </tbody>
          </table>
        </div>
        )}

      {!challanId && lineMode === "rows" && (
        <div className="overflow-x-auto px-2 pb-2 pt-3" data-testid="line-rows">
          <table className="w-full min-w-[80rem] text-sm">
            <thead className="text-left text-[0.75rem] text-muted-foreground">
              <tr>
                <th className="w-12 px-2 py-2 font-medium normal-case">Sr.</th>
                <th className="px-2 py-2 font-medium normal-case">Item Or Description</th>
                <th className="w-48 px-2 py-2 text-center font-medium">Warehouse</th>
                <th className="w-40 px-2 py-2 text-center font-medium">Godown</th>
                <th className="w-24 px-2 py-2 text-center font-medium">Qty</th>
                <th className="w-24 px-2 py-2 text-center font-medium">Alt Qty</th>
                <th className="w-28 px-2 py-2 text-center font-medium">Rate</th>
                <th className="w-28 px-2 py-2 text-center font-medium">Taxable</th>
                <th className="w-20 px-2 py-2 text-center font-medium normal-case">Info</th>
                <th className="w-24 px-2 py-2 text-center font-medium normal-case">Action</th>
              </tr>
            </thead>
            <tbody>
              {lines.map((l, i) => {
                const cell = "h-9 px-2 text-[0.8125rem]";
                const qty = parseFixed(l.quantity, 3), rate = rateMoney(l.rate), disc = parseFixed(l.discountPct || "0", 2), gst = parseFixed(l.gstRate, 2);
                const a = customer && qty !== null && rate !== null && disc !== null && gst !== null && disc <= BigInt(10000) ? computeLineOn(invoiceDate, qty, rate, disc, addTax ? gst : BigInt(0), intra) : null;
                const stock = choicesFor(l.itemId);
                return (
                  <tr key={l.key} className="border-t align-top">
                    <td className="px-2 py-2.5 text-muted-foreground tabular-nums">{i + 1}</td>
                    <td className="px-2 py-1.5">
                      <Lookup<ItemOption>
                        module="sales"
                        id={`line-${l.key}-desc`}
                        ariaLabel={`Line ${i + 1} description`}
                        className={cell}
                        placeholder={!customer ? "Choose a customer first" : !branchId ? "Choose a branch first" : "Search items"}
                        disabled={!customer || !branchId}
                        value={l.description}
                        onValueChange={(v) => setLine(l.key, { description: v, itemId: null, godownId: null, godownName: "", hsn: "", unit: "", rate: "", gstRate: "", altUnit: "", altFactor: "", altQty: "" })}
                        path={(q) => `invoices/items?q=${encodeURIComponent(q)}`}
                        itemState={itemLookupState}
                        onPick={(it) => {
                          setEntryError("");
                          const godown = choicesFor(it.id).choices[0];
                          setLine(l.key, { itemId: it.id, description: it.name, hsn: it.hsn, unit: it.unit, rate: it.rate, gstRate: it.gstRate,
                            altUnit: it.altUnit ?? "", altFactor: it.altFactor ?? "", masterAltUnit: it.altUnit ?? "", masterAltFactor: it.altFactor ?? "", altQty: altFromBase(l.quantity, it.altFactor ?? "") ?? "",
                            manufacturerId: null, packId: null, godownId: godown?.godownId ?? null, godownName: godown?.label ?? "" });
                        }}
                        render={(it) => (
                          <>
                            <div className="font-medium">{it.name}</div>
                            <div className="text-[0.75rem] text-muted-foreground">
                              {it.code} · {isServiceItem(it) ? "SAC" : "HSN"} {it.hsn} · ₹{formatAmount(it.rate)} per {it.unit} · GST {trimZeros(it.gstRate)}%
                              {!isServiceItem(it) && godownStock.isSuccess && !(godownStock.data?.rows ?? []).some((r) => r.itemId === it.id && Number(r.quantity) > 0) ? " · No godown stock" : ""}
                            </div>
                          </>
                        )}
                      />
                      {l.itemId && (
                        <MakerSelect itemId={l.itemId} maker={l.manufacturerId} pack={l.packId} locked={false} label={`Line ${i + 1}`}
                          onChange={(maker, pack) => setLine(l.key, { manufacturerId: maker, packId: pack })} />
                      )}
                    </td>
                    <WarehouseCell label={`Line ${i + 1} warehouse`} name={branch?.name ?? ""} />
                    <GodownCell label={`Line ${i + 1} godown`} name={l.godownName} note="" />
                    <QtyAltFields
                      line={l}
                      cell={cell}
                      qtyLabel={`Line ${i + 1} quantity`}
                      altLabel={`Line ${i + 1} alternate quantity`}
                      onChange={(patch) => setLine(l.key, patch)}
                    />
                    <td className="px-2 py-1.5">
                      <Input aria-label={`Line ${i + 1} rate`} className={cn(cell, "text-right tabular-nums")} inputMode="decimal" placeholder="0.00" value={l.rate}
                        onChange={(e) => setLine(l.key, { rate: e.target.value })}
                        onBlur={() => {
                          const v = parseFixed(l.rate, 2);
                          if (v !== null) setLine(l.key, { rate: formatFixed(v, 2) });
                        }} />
                    </td>
                    <TaxableCell
                      label={`Line ${i + 1} taxable`}
                      cell={cell}
                      line={l}
                      shown={a ? formatFixed(a.taxable, 2) : ""}
                      onRate={(rate) => setLine(l.key, { rate })}
                    />
                    <td className="px-2 py-1.5 text-right"><LineTaxInfo amounts={a} withTax={withTaxHeading(invoiceDate)} discount={l.discountPct} onDiscount={(discountPct) => setLine(l.key, { discountPct })} line={withInfoCharges(infoLine(l, branch?.name ?? "", a, invoiceDate, intra, totals), infoCharges)} charges={infoCharges} onCharges={setInfoCharges} addTax={addTax} onAddTax={setAddTax} taxOn={taxOn} taxOff={taxOff} taxEdit={taxEdit} onTaxEdit={setTaxEdit} calc={infoCalc(l, a, totals, invoiceDate, intra, true)} /></td>
                    <td className="px-2 py-1.5 text-right">
                      <div className="flex justify-end gap-1">
                        {i === lines.length - 1 && <Button type="button" size="sm" className="h-9" onClick={() => addRow(i)}>Add</Button>}
                        <Button type="button" variant="ghost" size="icon-sm" className="text-destructive hover:text-destructive" aria-label={`Delete line ${i + 1}`}
                          onClick={() => setLines((ls) => (ls.length === 1 ? [blankLine()] : ls.filter((x) => x.key !== l.key)))}>
                          <Trash2 />
                        </Button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      </Card>
      )}

      {(challanId || (lineMode === "card" && lines.length > 0)) && (
      <Card data-testid="saved-lines">
        <CardHeader title="Saved products" description={challanId ? "These lines come from the delivery challan." : "Saved lines stay here. The entry row above is ready for the next product."} />
        {challanId && (
          <p className="px-5 pt-2 text-[0.8125rem] text-muted-foreground" data-testid="from-challan">
            From delivery challan {seed?.number ?? ""}. Each line bills its challan line; the goods left stock with the challan, so this invoice moves no stock again.
          </p>
        )}
        {errors.lines && <p className="px-5 pt-2 text-[0.8125rem] text-destructive">{errors.lines}</p>}
        <div className="overflow-x-auto px-2 pb-2 pt-3">
          <table className="w-full min-w-[80rem] text-sm">
            <thead className="text-left text-[0.75rem] text-muted-foreground">
              <tr>
                <th className="w-12 px-2 py-2 font-medium normal-case">Sr.</th>
                <th className="px-2 py-2 font-medium normal-case">Item Or Description</th>
                <th className="w-48 px-2 py-2 text-center font-medium">Warehouse</th>
                <th className="w-40 px-2 py-2 text-center font-medium">Godown</th>
                <th className="w-24 px-2 py-2 text-center font-medium">Qty</th>
                <th className="w-24 px-2 py-2 text-center font-medium">Alt Qty</th>
                <th className="w-28 px-2 py-2 text-center font-medium">Rate</th>
                <th className="w-28 px-2 py-2 text-center font-medium">Taxable</th>
                <th className="w-20 px-2 py-2 text-center font-medium normal-case">Info</th>
                {!challanId && <th className="w-24 px-2 py-2 text-center font-medium normal-case">Action</th>}
              </tr>
            </thead>
            <tbody>
              {lines.map((l, i) => {
                const a = amounts[i];
                return (
                  <tr key={l.key} className="border-t align-top">
                    <td className="px-2 py-2.5 text-muted-foreground tabular-nums">{i + 1}</td>
                    <td className="px-2 py-2.5">
                      <div className="font-medium">{l.description}</div>
                      <CellError text={lineError(i, "description")} />
                      {l.itemId && (
                        <MakerSelect itemId={l.itemId} maker={l.manufacturerId} pack={l.packId} locked={!!l.makerLocked} label={`Line ${i + 1}`}
                          onChange={(maker, pack) => setLine(l.key, { manufacturerId: maker, packId: pack })} />
                      )}
                      <CellError text={lineError(i, "manufacturerId")} />
                      <CellError text={lineError(i, "hsn") || lineError(i, "unit") || lineError(i, "gstRate")} />
                    </td>
                    <td className="px-2 py-1.5"><Input aria-label={`Saved line ${i + 1} warehouse`} className={cn("h-9 px-2 text-[0.8125rem]", lockedField)} value={branch?.name ?? ""} readOnly tabIndex={-1} aria-disabled="true" /></td>
                    <td className="px-2 py-1.5"><Input aria-label={`Saved line ${i + 1} godown`} className={cn("h-9 px-2 text-[0.8125rem]", lockedField)} value={l.godownName} readOnly tabIndex={-1} aria-disabled="true" /></td>
                    <td className="px-2 py-2.5 text-right tabular-nums">{trimZeros(l.quantity)}</td>
                    <td className="px-2 py-2.5 text-right tabular-nums">{l.altQty || "—"}</td>
                    <td className="px-2 py-2.5 text-right tabular-nums">{formatAmount(l.rate)}</td>
                    <td className="px-2 py-1.5"><Input aria-label={`Saved line ${i + 1} taxable`} className={cn("h-9 px-2 text-right text-[0.8125rem] tabular-nums", lockedField)} value={a ? formatAmount(a.taxable) : ""} readOnly tabIndex={-1} aria-disabled="true" /></td>
                    <td className="px-2 py-1.5 text-right"><LineTaxInfo amounts={a} withTax={withTaxHeading(invoiceDate)} discount={l.discountPct} onDiscount={challanId ? undefined : (discountPct) => setLine(l.key, { discountPct })} line={withInfoCharges(infoLine(l, branch?.name ?? "", a, invoiceDate, intra, totals), infoCharges)} charges={infoCharges} onCharges={setInfoCharges} addTax={addTax} onAddTax={setAddTax} taxOn={taxOn} taxOff={taxOff} taxEdit={taxEdit} onTaxEdit={setTaxEdit} calc={infoCalc(l, a, totals, invoiceDate, intra, true)} /></td>
                    {!challanId && (
                    <td className="px-2 py-1.5">
                      <div className="flex justify-end gap-1">
                        <Button type="button" variant="ghost" size="icon-sm" aria-label={`Edit line ${i + 1}`} onClick={() => editLine(l.key)}>
                          <Pencil className="text-muted-foreground" />
                        </Button>
                        <Button type="button" variant="ghost" size="icon-sm" className="text-destructive hover:text-destructive" aria-label={`Delete line ${i + 1}`} onClick={() => deleteLine(l.key, i)}>
                          <Trash2 />
                        </Button>
                      </div>
                    </td>
                    )}
                  </tr>
                );
              })}
            </tbody>
            <tfoot>
              <tr className="border-t font-medium">
                <td className="px-2 py-2.5" />
                <td className="px-2 py-2.5">Grand total</td>
                <td className="px-2 py-2.5" />
                <td className="px-2 py-2.5" />
                <td className="px-2 py-2.5 text-right tabular-nums">{sumFixed(lines.map((l) => l.quantity), 3)}</td>
                <td className="px-2 py-2.5 text-right tabular-nums">{sumFixed(lines.map((l) => l.altQty), 3)}</td>
                <td className="px-2 py-2.5" />
                <td className="px-2 py-2.5 text-right tabular-nums">{formatAmount(totals.subtotal)}</td>
                <td className="px-2 py-1.5 text-right"><LineTaxInfo amounts={{ taxable: totals.subtotal, cgst: totals.cgst, sgst: totals.sgst, igst: totals.igst, total: totals.total } as LineAmounts} withTax={withTaxHeading(invoiceDate)} line={withInfoCharges({ description: "Grand total", warehouse: branch?.name ?? "", godown: "", quantity: sumFixed(lines.map((l) => l.quantity), 3), altQty: sumFixed(lines.map((l) => l.altQty), 3), rate: "", taxable: formatAmount(totals.subtotal), addAmount: "0.00", addAmount2: "0.00", lessAmount: formatAmount(lines.reduce((sum, l) => sum + lessPaise(l, invoiceDate, intra), BigInt(0))), lessOther: "0.00", totalTaxable: formatAmount(totals.subtotal) }, infoCharges)} charges={infoCharges} onCharges={setInfoCharges} addTax={addTax} onAddTax={setAddTax} taxOn={taxOn} taxOff={taxOff} taxEdit={taxEdit} onTaxEdit={setTaxEdit} calc={{ date: invoiceDate, intra, gstRate: "", inTotals: true, savedTaxable: totals.subtotal, savedCgst: totals.cgst, savedSgst: totals.sgst, savedIgst: totals.igst, otherTaxable: BigInt(0), otherCgst: BigInt(0), otherSgst: BigInt(0), otherIgst: BigInt(0), wholeInvoice: true, parts: lines.map((l) => { const qty = parseFixed(l.quantity, 3), rate = rateMoney(l.rate), disc = parseFixed(l.discountPct || "0", 2); const taxable = qty !== null && rate !== null && disc !== null && disc <= BigInt(10000) ? computeLineOn(invoiceDate, qty, rate, disc, BigInt(0), intra).taxable : BigInt(0); return { taxable, gstRate: l.gstRate }; }) }} /></td>
                {!challanId && <td className="px-2 py-2.5" />}
              </tr>
            </tfoot>
          </table>
        </div>
      </Card>
      )}

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_24rem]">
        {shows(liveFields("sales-invoices"), "notes", "form") && (
        <Card>
          <CardHeader title={labelOf(liveFields("sales-invoices"), "notes")} description="Printed on the invoice: delivery details, bank account for payment, terms." />
          <CardBody>
            <Textarea
              aria-label={labelOf(liveFields("sales-invoices"), "notes")}
              rows={5}
              maxLength={1000}
              value={notes}
              aria-invalid={!!errors.notes}
              onChange={(e) => setNotes(e.target.value)}
            />
            {errors.notes && <p className="mt-1 text-[0.8125rem] text-destructive">{errors.notes}</p>}
          </CardBody>
        </Card>
        )}
        <Card>
          <CardBody className="space-y-2 text-sm">
            <TotalRow label="Taxable value" value={shownTotals.subtotal} />
            {usesGST(invoiceDate) && intra ? (
              <>
                <TotalRow label="CGST" value={shownTotals.cgst} />
                <TotalRow label="SGST" value={shownTotals.sgst} />
              </>
            ) : (
              <TotalRow label={taxLabel(invoiceDate, intra)} value={intra ? shownTotals.cgst : shownTotals.igst} />
            )}
            <TotalRow label="Round off" value={shownTotals.roundOff} muted />
            <div className="flex items-baseline justify-between border-t pt-3">
              <span className="font-semibold">Total</span>
              <span className="text-xl font-semibold tabular-nums">₹{formatAmount(shownTotals.total)}</span>
            </div>
            <p className="text-[0.75rem] text-muted-foreground">{amountInWords(formatFixed(shownTotals.total, 2))}</p>
            {amounts.some((a) => a === null) && (
              <p className="text-[0.75rem] text-destructive">Lines with a missing or invalid quantity, rate or discount are left out until fixed.</p>
            )}
          </CardBody>
        </Card>
      </div>

      <div className="sticky bottom-4 z-20">
        <Card className="flex flex-wrap items-center justify-end gap-2 px-4 py-3 shadow-lg">
          <span className="mr-auto text-[0.8125rem] text-muted-foreground">
            {invoice ? `Draft · saved ${invoice.updatedBy ? `by ${invoice.updatedBy}` : `by ${invoice.createdBy}`}` : "Not saved yet"}
          </span>
          <Link href={href(invoice ? `sales/invoices/${invoice.id}` : "sales/invoices")} className={buttonClass("ghost")}>
            Cancel
          </Link>
          <Button type="submit" variant={canApprove ? "outline" : "primary"} disabled={entry.blocked || (!invoice && !identity.ready)} loading={save.isPending && save.variables === false}>
            Save draft
          </Button>
          {canApprove && (
            <Button type="button" loading={save.isPending && save.variables === true} disabled={save.isPending || entry.blocked || (!invoice && !identity.ready)} onClick={() => submit(true)}>
              Save and approve
            </Button>
          )}
        </Card>
      </div>

      {dispatchHover && !dispatchOpen && (
        <div role="tooltip" aria-label="Dispatch preview" className="pointer-events-none fixed left-1/2 top-[12vh] z-50 max-h-[76vh] w-[calc(100%-2rem)] max-w-5xl -translate-x-1/2 overflow-y-auto rounded-xl border bg-popover shadow-2xl">
          <GatePassDialog value={gatePass} readOnly onChange={setGatePass} onClose={() => setDispatchHover(false)} />
        </div>
      )}
      {dispatchOpen && (
        <GatePassDialog value={gatePass} onChange={setGatePass} onClose={() => setDispatchOpen(false)} />
      )}
      {newCustomer && <CustomerDialog customer={null} onClose={() => setNewCustomer(false)} onSaved={pickCustomer} />}
    </form>
  );
}

function TotalRow({ label, value, muted }: { label: string; value: bigint; muted?: boolean }) {
  return (
    <div className={cn("flex justify-between", muted && "text-muted-foreground")}>
      <span>{label}</span>
      <span className="tabular-nums">{formatAmount(value)}</span>
    </div>
  );
}

function CellError({ text }: { text?: string }) {
  return text ? <p className="mt-1 text-[0.75rem] leading-tight text-destructive">{text}</p> : null;
}

type GatePass = {
  transporterType: "" | "registered" | "unregistered" | "party";
  transporterName: string;
  transporterMobile: string;
  truckText: boolean;
  truckNo: string;
  driverName: string;
  driverMobile: string;
  receivedBy: string;
  receiverMobile: string;
  remark: string;
};

const blankGatePass = (): GatePass => ({
  transporterType: "",
  transporterName: "",
  transporterMobile: "",
  truckText: false,
  truckNo: "",
  driverName: "",
  driverMobile: "",
  receivedBy: "",
  receiverMobile: "",
  remark: "",
});

function GatePassDialog({
  value,
  onChange,
  onClose,
  readOnly,
}: {
  value: GatePass;
  onChange: (next: GatePass) => void;
  onClose: () => void;
  readOnly?: boolean;
}) {
  const [draft, setDraft] = useState(value);
  const set = (patch: Partial<GatePass>) => { if (!readOnly) setDraft((cur) => ({ ...cur, ...patch })); };
  const locked = !!readOnly;
  const panel = (
    <>
      <div className="flex items-center justify-between border-b px-5 py-3">
        <h2 className="text-base font-semibold">Dispatch Detail Information</h2>
        {!locked && (
          <button type="button" className="rounded p-1 text-muted-foreground hover:bg-hover hover:text-foreground" aria-label="Close gate pass" onClick={onClose}>
            ×
          </button>
        )}
      </div>
      <div className="space-y-4 p-5">
        <div className="grid gap-4 md:grid-cols-12">
          <div className="md:col-span-4">
            <Field label="Transporter Type" htmlFor="gp-transporter-type">
              <Select id="gp-transporter-type" value={draft.transporterType} disabled={locked} onChange={(e) => set({ transporterType: e.target.value as GatePass["transporterType"], transporterName: "" })}>
                <option value="">Select Transporter Type</option>
                <option value="registered">Registered Transporter</option>
                <option value="unregistered">Unregistered Transporter</option>
                <option value="party">Party Self Transporter</option>
              </Select>
            </Field>
          </div>
          <div className="md:col-span-4">
            <Field label="Transporter Name" htmlFor="gp-transporter">
              {draft.transporterType === "registered" ? (
                <Select id="gp-transporter" value={draft.transporterName} disabled={locked} onChange={(e) => set({ transporterName: e.target.value })}>
                  <option value="">Select Transporter</option>
                </Select>
              ) : (
                <Input id="gp-transporter" placeholder="Enter Transporter Name" value={draft.transporterName} readOnly={locked} onChange={(e) => set({ transporterName: e.target.value })} />
              )}
            </Field>
          </div>
          <div className="md:col-span-4">
            <Field label="Transporter Mobile No" htmlFor="gp-transporter-mobile">
              <Input id="gp-transporter-mobile" placeholder="Enter Mobile No" value={draft.transporterMobile} readOnly={locked} onChange={(e) => set({ transporterMobile: e.target.value })} />
            </Field>
          </div>
        </div>
        <div className="grid gap-4 md:grid-cols-12">
          <div className="md:col-span-4">
            <div className="space-y-2">
              <div className="flex items-center gap-2">
                <Label htmlFor="gp-truck">Truck No / Vehicle No</Label>
                <Switch
                  size="sm"
                  checked={draft.truckText}
                  disabled={locked}
                  aria-label="Truck No / Vehicle No text entry"
                  onCheckedChange={(truckText) => set({ truckText, truckNo: "" })}
                />
              </div>
              {locked || draft.truckText ? (
                <Input id="gp-truck" aria-label="Truck No / Vehicle No" placeholder={draft.truckText ? "Enter Truck Number" : "Search Truck / Vehicle"} value={draft.truckNo} readOnly={locked} onChange={(e) => set({ truckNo: e.target.value })} />
              ) : (
                <Lookup<{ id: string; vehicleNo: string }>
                  module="sales"
                  id="gp-truck"
                  ariaLabel="Truck No / Vehicle No"
                  placeholder="Search Truck / Vehicle"
                  path={(q) => `invoices/vehicles?q=${encodeURIComponent(q)}`}
                  value={draft.truckNo}
                  onValueChange={(truckNo) => set({ truckNo })}
                  render={(v) => v.vehicleNo}
                  onPick={(v) => set({ truckNo: v.vehicleNo })}
                />
              )}
            </div>
          </div>
          <div className="md:col-span-4">
            <Field label="Driver Name" htmlFor="gp-driver">
              <Input id="gp-driver" placeholder="Enter Driver Name" value={draft.driverName} readOnly={locked} onChange={(e) => set({ driverName: e.target.value })} />
            </Field>
          </div>
          <div className="md:col-span-4">
            <Field label="Driver Mobile No" htmlFor="gp-driver-mobile">
              <Input id="gp-driver-mobile" placeholder="Enter Driver Mobile No" value={draft.driverMobile} readOnly={locked} onChange={(e) => set({ driverMobile: e.target.value })} />
            </Field>
          </div>
        </div>
        <div className="grid gap-4 md:grid-cols-12">
          <div className="md:col-span-4">
            <Field label="Document Received By" htmlFor="gp-receiver">
              <Input id="gp-receiver" placeholder="Enter Receiver Name" value={draft.receivedBy} readOnly={locked} onChange={(e) => set({ receivedBy: e.target.value })} />
            </Field>
          </div>
          <div className="md:col-span-4">
            <Field label="Receiver Mobile No" htmlFor="gp-receiver-mobile">
              <Input id="gp-receiver-mobile" placeholder="Enter Receiver Mobile No" value={draft.receiverMobile} readOnly={locked} onChange={(e) => set({ receiverMobile: e.target.value })} />
            </Field>
          </div>
          <div className="md:col-span-4">
            <Field label="Remark" htmlFor="gp-remark">
              <Input id="gp-remark" placeholder="Enter Remark" value={draft.remark} readOnly={locked} onChange={(e) => set({ remark: e.target.value })} />
            </Field>
          </div>
        </div>
        {!locked && (
          <div className="flex justify-end gap-3 pt-2">
            <Button type="button" variant="primary" onClick={() => { onChange(draft); onClose(); }}>
              Save
            </Button>
            <Button type="button" className="bg-[#f26b4d] text-white hover:bg-[#e45d40]" onClick={onClose}>
              Close
            </Button>
            <Button type="button" className="bg-[#1f9d4a] text-white hover:bg-[#18853e]" onClick={() => setDraft(blankGatePass())}>
              Clear
            </Button>
          </div>
        )}
      </div>
    </>
  );
  if (locked) return panel;
  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose(); }}>
      <DialogContent title="Dispatch Detail Information" description="Dispatch detail information" className="max-h-[76vh] max-w-5xl overflow-y-auto">
        {panel}
      </DialogContent>
    </Dialog>
  );
}

const lineModeKey = (userId: string) => `spj-invoice-line-mode:${userId}`;

function loadInvoiceLineMode(userId: string): "card" | "rows" {
  try {
    return localStorage.getItem(lineModeKey(userId)) === "rows" ? "rows" : "card";
  } catch {
    return "card";
  }
}

function saveInvoiceLineMode(userId: string, mode: "card" | "rows") {
  try {
    localStorage.setItem(lineModeKey(userId), mode);
  } catch {}
}

const lockedField = "cursor-pointer bg-muted text-muted-foreground";

function QtyAltFields({
  line,
  cell,
  qtyLabel,
  altLabel,
  onChange,
}: {
  line: LineDraft;
  cell: string;
  qtyLabel: string;
  altLabel: string;
  onChange: (patch: Partial<LineDraft>) => void;
}) {
  const qtyRef = useRef<HTMLInputElement>(null);
  const altRef = useRef<HTMLInputElement>(null);
  const altOpen = line.qtyFrom === "alt";
  const open = (source: "qty" | "alt") => {
    onChange({ qtyFrom: source });
    queueMicrotask(() => (source === "alt" ? altRef : qtyRef).current?.focus());
  };
  return (
    <>
      <td className="px-2 py-1.5">
        <Input
          ref={qtyRef}
          aria-label={qtyLabel}
          className={cn(cell, "text-right tabular-nums", altOpen && lockedField)}
          inputMode="decimal"
          value={line.quantity}
          readOnly={altOpen}
          aria-disabled={altOpen}
          tabIndex={altOpen ? -1 : 0}
          onMouseDown={() => { if (altOpen) open("qty"); }}
          onChange={(e) => {
            const quantity = e.target.value;
            onChange({ qtyFrom: "qty", quantity, altQty: line.altFactor && line.altUnit === line.masterAltUnit ? (altFromBase(quantity, line.altFactor) ?? "") : line.altQty });
          }}
        />
      </td>
      <td className="px-2 py-1.5">
        <Input
          ref={altRef}
          aria-label={altLabel}
          className={cn(cell, "text-right tabular-nums", !altOpen && lockedField)}
          inputMode="decimal"
          value={line.altQty}
          readOnly={!altOpen}
          aria-disabled={!altOpen}
          tabIndex={!altOpen ? -1 : 0}
          onMouseDown={() => { if (!altOpen) open("alt"); }}
          onChange={(e) => {
            const altQty = e.target.value;
            const quantity = line.altFactor && line.altUnit === line.masterAltUnit ? baseFromAlt(altQty, line.altFactor) : null;
            onChange(quantity ? { qtyFrom: "alt", altQty, quantity } : { qtyFrom: "alt", altQty });
          }}
        />
      </td>
    </>
  );
}

function WarehouseCell({ label, name }: { label: string; name: string }) {
  return (
    <td className="px-2 py-1.5">
      <Input aria-label={label} className={cn("h-9 px-2 text-[0.8125rem]", lockedField)} value={name} readOnly tabIndex={-1} aria-disabled="true" />
    </td>
  );
}

function GodownCell({ label, name, note }: { label: string; name: string; note: string }) {
  return (
    <td className="px-2 py-1.5">
      <Input aria-label={label} className={cn("h-9 px-2 text-[0.8125rem]", lockedField)} value={name} readOnly tabIndex={-1} aria-disabled="true" />
      {note && <p className="mt-1 text-[0.75rem] text-destructive">{note}</p>}
    </td>
  );
}

/** Amount divided by quantity, kept to at most 3 decimals. */
/** Invoice rates are stored with 2 decimals. A third decimal is rounded for the amount and the save. */
function rateMoney(rate: string) {
  const three = parseFixed(rate, 3);
  if (three !== null) return (three + BigInt(5)) / BigInt(10);
  return parseFixed(rate, 2);
}

function rateText(rate: string) {
  const money = rateMoney(rate);
  return money === null ? rate : formatFixed(money, 2);
}

function rateFromTaxable(amount: string, quantity: string) {
  const taxable = parseFixed(amount, 2);
  const qty = parseFixed(quantity, 3);
  if (taxable === null || qty === null || qty === BigInt(0)) return null;
  const scaled = (taxable * BigInt(10000) + qty / BigInt(2)) / qty;
  const text = formatFixed(scaled, 3).replace(/0$/, "").replace(/\.$/, "");
  return text.includes(".") && text.split(".")[1].length < 2 ? formatFixed(scaled, 2) : text;
}

function TaxableCell({
  label,
  cell,
  line,
  shown,
  onRate,
}: {
  label: string;
  cell: string;
  line: LineDraft;
  shown: string;
  onRate: (rate: string) => void;
}) {
  const ref = useRef<HTMLInputElement>(null);
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState(shown);
  const value = open ? draft : shown;
  return (
    <td className="px-2 py-1.5">
      <Input
        ref={ref}
        aria-label={label}
        className={cn(cell, "text-right tabular-nums", !open && lockedField)}
        inputMode="decimal"
        value={value}
        readOnly={!open}
        aria-disabled={!open}
        tabIndex={open ? 0 : -1}
        onMouseDown={() => {
          if (open) return;
          setDraft(shown);
          setOpen(true);
          queueMicrotask(() => ref.current?.focus());
        }}
        onChange={(e) => {
          const amount = e.target.value;
          setDraft(amount);
          const rate = rateFromTaxable(amount, line.quantity);
          if (rate) onRate(rate);
        }}
        onBlur={() => setOpen(false)}
      />
    </td>
  );
}

type InfoLine = {
  description: string;
  warehouse: string;
  godown: string;
  quantity: string;
  altQty: string;
  rate: string;
  taxable: string;
  addAmount: string;
  addAmount2: string;
  lessAmount: string;
  lessOther: string;
  totalTaxable: string;
};

function lessPaise(line: Pick<LineDraft, "quantity" | "rate" | "discountPct">, date: string, intra: boolean) {
  const qty = parseFixed(line.quantity, 3), rate = rateMoney(line.rate), disc = parseFixed(line.discountPct || "0", 2);
  if (qty === null || rate === null || disc === null || disc > BigInt(10000)) return BigInt(0);
  const gross = computeLineOn(date, qty, rate, BigInt(0), BigInt(0), intra).taxable;
  const net = computeLineOn(date, qty, rate, disc, BigInt(0), intra).taxable;
  return gross - net;
}

type InfoCalc = {
  date: string;
  intra: boolean;
  gstRate: string;
  inTotals: boolean;
  savedTaxable: bigint;
  savedCgst: bigint;
  savedSgst: bigint;
  savedIgst: bigint;
  otherTaxable: bigint;
  otherCgst: bigint;
  otherSgst: bigint;
  otherIgst: bigint;
  wholeInvoice: boolean;
  parts: { taxable: bigint; gstRate: string }[];
};

function infoCalc(
  line: LineDraft,
  amounts: LineAmounts | null,
  totals: { subtotal: bigint; cgst: bigint; sgst: bigint; igst: bigint },
  date: string,
  intra: boolean,
  inTotals: boolean,
): InfoCalc {
  const savedTaxable = amounts?.taxable ?? BigInt(0);
  const savedCgst = amounts?.cgst ?? BigInt(0);
  const savedSgst = amounts?.sgst ?? BigInt(0);
  const savedIgst = amounts?.igst ?? BigInt(0);
  return {
    date,
    intra,
    gstRate: line.gstRate,
    inTotals,
    savedTaxable,
    savedCgst,
    savedSgst,
    savedIgst,
    otherTaxable: inTotals ? totals.subtotal - savedTaxable : totals.subtotal,
    otherCgst: inTotals ? totals.cgst - savedCgst : totals.cgst,
    otherSgst: inTotals ? totals.sgst - savedSgst : totals.sgst,
    otherIgst: inTotals ? totals.igst - savedIgst : totals.igst,
    wholeInvoice: false,
    parts: [],
  };
}

function chargePaise(value: string) {
  if (zeroAmount(value)) return BigInt(0);
  return moneyPaise(value);
}

function invoiceTax(calc: InfoCalc, chargeNet: bigint, addTax: boolean) {
  let cgst = BigInt(0), sgst = BigInt(0), igst = BigInt(0);
  const base = calc.parts.reduce((sum, part) => sum + part.taxable, BigInt(0));
  let used = BigInt(0);
  calc.parts.forEach((part, i) => {
    const share = i === calc.parts.length - 1 ? chargeNet - used : base === BigInt(0) ? BigInt(0) : (chargeNet * part.taxable) / base;
    used += share;
    const taxed = taxOnAmount(calc.date, part.taxable + share, part.gstRate, calc.intra, addTax);
    cgst += taxed.cgst;
    sgst += taxed.sgst;
    igst += taxed.igst;
  });
  return { cgst, sgst, igst };
}

function infoPreview(
  line: InfoLine,
  calc: InfoCalc,
  discount: string,
  charges: InfoCharges,
  addTax: boolean,
  taxEdit: TaxEdit | null,
  taxOn: TaxView,
) {
  const disc = zeroAmount(discount) ? BigInt(0) : parseFixed(discount, 2);
  const qty = parseFixed(line.quantity, 3), rate = rateMoney(line.rate);
  let lineTaxable = calc.savedTaxable;
  if (!calc.wholeInvoice && disc !== null && qty !== null && rate !== null && disc <= BigInt(10000)) {
    lineTaxable = computeLineOn(calc.date, qty, rate, disc, BigInt(0), calc.intra).taxable;
  }
  const chargeNet = chargePaise(charges.addAmount) + chargePaise(charges.addAmount2) - chargePaise(charges.lessAmount) - chargePaise(charges.lessOther);
  const rawTaxable = calc.otherTaxable + lineTaxable + chargeNet;
  const totalTaxable = rawTaxable > BigInt(0) ? rawTaxable : BigInt(0);
  let cgst = BigInt(0), sgst = BigInt(0), igst = BigInt(0);
  if (addTax && taxEdit) {
    cgst = moneyPaise(taxEdit.cgst);
    sgst = moneyPaise(taxEdit.sgst);
    igst = moneyPaise(taxEdit.igst);
  } else if (addTax && calc.wholeInvoice && chargeNet === BigInt(0) && !taxEdit) {
    return {
      taxable: line.taxable,
      totalTaxable: formatAmount(totalTaxable),
      tax: withRound(totalTaxable, taxOn, false),
    };
  } else if (addTax && calc.wholeInvoice) {
    ({ cgst, sgst, igst } = invoiceTax(calc, chargeNet, true));
  } else if (addTax) {
    const taxedLine = taxOnAmount(calc.date, lineTaxable + chargeNet, calc.gstRate, calc.intra, true);
    cgst = calc.otherCgst + taxedLine.cgst;
    sgst = calc.otherSgst + taxedLine.sgst;
    igst = calc.otherIgst + taxedLine.igst;
  }
  const view = taxView({ cgst, sgst, igst, total: totalTaxable + cgst + sgst + igst });
  return {
    taxable: calc.wholeInvoice ? line.taxable : formatAmount(lineTaxable),
    totalTaxable: formatAmount(totalTaxable),
    tax: withRound(totalTaxable, view, !!taxEdit),
  };
}

function withRound(taxable: bigint, tax: TaxView, manual: boolean): TaxView {
  const gross = taxable + moneyPaise(tax.totalTax);
  if (manual) return { ...tax, grandTotal: formatAmount(gross) };
  const rounded = computeTotals([{ taxable, cgst: moneyPaise(tax.cgst), sgst: moneyPaise(tax.sgst), igst: moneyPaise(tax.igst), total: gross }]);
  return { ...tax, grandTotal: formatAmount(rounded.total) };
}

function taxOnAmount(date: string, taxable: bigint, gstRate: string, intra: boolean, addTax: boolean): LineAmounts {
  const gst = addTax ? (parseFixed(gstRate || "0", 2) ?? BigInt(0)) : BigInt(0);
  const base = taxable > BigInt(0) ? taxable : BigInt(0);
  return computeLineOn(date, BigInt(1000), base, BigInt(0), gst, intra);
}

function infoLine(
  line: LineDraft,
  warehouse: string,
  amounts: LineAmounts | null,
  date: string,
  intra: boolean,
  totals: { roundOff: bigint; subtotal: bigint },
): InfoLine {
  return {
    description: line.description,
    warehouse,
    godown: line.godownName,
    quantity: line.quantity,
    altQty: line.altQty,
    rate: line.rate,
    taxable: amounts ? formatAmount(amounts.taxable) : "",
    addAmount: "0.00",
    addAmount2: "0.00",
    lessAmount: formatAmount(lessPaise(line, date, intra)),
    lessOther: "0.00",
    totalTaxable: formatAmount(totals.subtotal),
  };
}

type InfoCharges = { addAmount: string; addAmount2: string; lessAmount: string; lessOther: string };

const blankInfoCharges = (): InfoCharges => ({ addAmount: "", addAmount2: "", lessAmount: "", lessOther: "" });

function withInfoCharges(line: InfoLine, charges: InfoCharges): InfoLine {
  return {
    ...line,
    addAmount: charges.addAmount || "0.00",
    addAmount2: charges.addAmount2 || "0.00",
    lessAmount: charges.lessAmount || "0.00",
    lessOther: charges.lessOther || "0.00",
  };
}

function zeroAmount(value: string) {
  const n = parseFixed(value.replaceAll(",", ""), 2);
  return value.trim() === "" || value === "-" || value === "." || value === "-." || n === BigInt(0);
}

type TaxView = { cgst: string; sgst: string; igst: string; totalTax: string; grandTotal: string };
type TaxEdit = { cgst: string; sgst: string; igst: string };

function moneyPaise(value: string) {
  return parseFixed(value.replaceAll(",", ""), 2) ?? BigInt(0);
}

function editedTotals(subtotal: bigint, edit: TaxEdit) {
  const cgst = moneyPaise(edit.cgst), sgst = moneyPaise(edit.sgst), igst = moneyPaise(edit.igst);
  const total = subtotal + cgst + sgst + igst;
  return { subtotal, cgst, sgst, igst, roundOff: BigInt(0), total };
}

function editedTaxView(taxable: string, edit: TaxEdit): TaxView {
  const totals = editedTotals(moneyPaise(taxable), edit);
  return taxView(totals);
}

function taxView(totals: { cgst: bigint; sgst: bigint; igst: bigint; total: bigint }): TaxView {
  return {
    cgst: formatAmount(totals.cgst),
    sgst: formatAmount(totals.sgst),
    igst: formatAmount(totals.igst),
    totalTax: formatAmount(totals.cgst + totals.sgst + totals.igst),
    grandTotal: formatAmount(totals.total),
  };
}

function amountText(value: string, negative: boolean) {
  if (negative) return value === "-" || value === "-." || /^-?\d*(\.\d{0,2})?$/.test(value);
  return /^\d*(\.\d{0,2})?$/.test(value);
}

function InfoBox({ label, htmlFor, value }: { label: string; htmlFor: string; value: string }) {
  return (
    <Field label={label} htmlFor={htmlFor}>
      <Input id={htmlFor} aria-label={label} className={lockedField} value={value} readOnly tabIndex={-1} aria-disabled="true" />
    </Field>
  );
}

function InfoTaxField({
  label,
  htmlFor,
  value,
  editable,
  onEnable,
  onChange,
}: {
  label: string;
  htmlFor: string;
  value: string;
  editable: boolean;
  onEnable?: () => void;
  onChange?: (value: string) => void;
}) {
  return (
    <Field label={label} htmlFor={htmlFor}>
      <Input
        id={htmlFor}
        aria-label={label}
        className={editable ? undefined : lockedField}
        inputMode="decimal"
        value={value}
        readOnly={!editable}
        tabIndex={editable ? 0 : -1}
        aria-disabled={!editable}
        onDoubleClick={() => onEnable?.()}
        onChange={(e) => { if (editable && amountText(e.target.value, false)) onChange?.(e.target.value); }}
      />
    </Field>
  );
}

function InfoAmount({
  label,
  htmlFor,
  value,
  negative,
  onChange,
}: {
  label: string;
  htmlFor: string;
  value: string;
  negative?: boolean;
  onChange: (value: string) => void;
}) {
  return (
    <Field label={label} htmlFor={htmlFor}>
      <Input
        id={htmlFor}
        aria-label={label}
        inputMode="decimal"
        value={value}
        onFocus={() => { if (zeroAmount(value)) onChange(""); }}
        onBlur={() => { if (zeroAmount(value)) onChange("0.00"); }}
        onChange={(e) => { if (amountText(e.target.value, !!negative)) onChange(e.target.value); }}
      />
    </Field>
  );
}

function LineTaxInfo({
  amounts,
  withTax,
  discount,
  onDiscount,
  line,
  charges,
  onCharges,
  addTax,
  onAddTax,
  taxOn,
  taxOff,
  taxEdit,
  onTaxEdit,
  calc,
}: {
  amounts: LineAmounts | null;
  withTax: string;
  discount?: string;
  onDiscount?: (value: string) => void;
  line: InfoLine;
  charges: InfoCharges;
  onCharges: (next: InfoCharges) => void;
  addTax: boolean;
  onAddTax: (next: boolean) => void;
  taxOn: TaxView;
  taxOff: TaxView;
  taxEdit: TaxEdit | null;
  onTaxEdit: (next: TaxEdit | null) => void;
  calc: InfoCalc;
}) {
  const [open, setOpen] = useState(false);
  const [draftDiscount, setDraftDiscount] = useState(discount ?? "");
  const [draftCharges, setDraftCharges] = useState(charges);
  const [draftAddTax, setDraftAddTax] = useState(addTax);
  const [draftTax, setDraftTax] = useState<TaxEdit | null>(taxEdit);
  const [cgstOpen, setCgstOpen] = useState(false);
  const [igstOpen, setIgstOpen] = useState(false);
  const [hover, setHover] = useState(false);
  const savedDiscount = discount && !zeroAmount(discount) ? discount : "0.00";
  const savedCharges = {
    addAmount: charges.addAmount || "0.00",
    addAmount2: charges.addAmount2 || "0.00",
    lessAmount: charges.lessAmount || "0.00",
    lessOther: charges.lessOther || "0.00",
  };
  const viewDiscount = open ? draftDiscount : savedDiscount;
  const viewCharges = open ? draftCharges : savedCharges;
  const viewAddTax = open ? draftAddTax : addTax;
  const viewTaxEdit = open ? draftTax : taxEdit;
  const preview = infoPreview(line, calc, viewDiscount, viewCharges, viewAddTax, viewTaxEdit, taxOn);
  const tax = preview.tax;
  const cgstValue = viewTaxEdit?.cgst ?? tax.cgst;
  const sgstValue = viewTaxEdit?.sgst ?? tax.sgst;
  const igstValue = viewTaxEdit?.igst ?? tax.igst;
  const openDialog = () => {
    setHover(false);
    setDraftDiscount(savedDiscount);
    setDraftCharges(savedCharges);
    setDraftAddTax(addTax);
    setDraftTax(taxEdit);
    setCgstOpen(false);
    setIgstOpen(false);
    setOpen(true);
  };
  const panel = (readOnly: boolean) => (
    <>
      <div className="flex items-start justify-between gap-3 border-b px-5 py-3">
        <div className="grid min-w-0 flex-1 gap-4 md:grid-cols-12">
          <div className="md:col-span-6">
            <InfoBox label="Item Or Description" htmlFor="line-info-item" value={line.description} />
          </div>
          <div className="md:col-span-3">
            <InfoBox label="Warehouse" htmlFor="line-info-warehouse" value={line.warehouse} />
          </div>
          <div className="md:col-span-3">
            <InfoBox label="Godown" htmlFor="line-info-godown" value={line.godown} />
          </div>
        </div>
        {!readOnly && (
          <button type="button" className="mt-1 rounded p-1 text-muted-foreground hover:bg-hover hover:text-foreground" aria-label="Close info" onClick={() => setOpen(false)}>
            ×
          </button>
        )}
      </div>
      <div className="space-y-4 p-5">
        <div className="grid gap-4 md:grid-cols-5">
          <InfoBox label="Qty" htmlFor="line-info-qty" value={line.quantity} />
          <InfoBox label="Alt Qty" htmlFor="line-info-alt-qty" value={line.altQty} />
          <InfoBox label="Rate" htmlFor="line-info-rate" value={line.rate} />
          {!readOnly && onDiscount ? (
            <InfoAmount label="Disc %" htmlFor="line-info-discount" value={viewDiscount} onChange={(value) => { setDraftDiscount(value); setDraftTax(null); }} />
          ) : (
            <InfoBox label="Disc %" htmlFor="line-info-discount" value={viewDiscount} />
          )}
          <InfoBox label="Taxable Value" htmlFor="line-info-taxable" value={preview.taxable} />
        </div>
        <div className="grid gap-4 md:grid-cols-5">
          {readOnly ? (
            <>
              <InfoBox label="Add Amount" htmlFor="line-info-add" value={viewCharges.addAmount} />
              <InfoBox label="Add Amount" htmlFor="line-info-add-2" value={viewCharges.addAmount2} />
              <InfoBox label="Less Freight amount" htmlFor="line-info-less" value={viewCharges.lessAmount} />
              <InfoBox label="Less Other Amount" htmlFor="line-info-less-other" value={viewCharges.lessOther} />
            </>
          ) : (
            <>
              <InfoAmount label="Add Amount" htmlFor="line-info-add" value={viewCharges.addAmount} onChange={(addAmount) => { setDraftCharges((cur) => ({ ...cur, addAmount })); setDraftTax(null); }} />
              <InfoAmount label="Add Amount" htmlFor="line-info-add-2" value={viewCharges.addAmount2} onChange={(addAmount2) => { setDraftCharges((cur) => ({ ...cur, addAmount2 })); setDraftTax(null); }} />
              <InfoAmount label="Less Freight amount" htmlFor="line-info-less" value={viewCharges.lessAmount} onChange={(lessAmount) => { setDraftCharges((cur) => ({ ...cur, lessAmount })); setDraftTax(null); }} />
              <InfoAmount label="Less Other Amount" htmlFor="line-info-less-other" value={viewCharges.lessOther} onChange={(lessOther) => { setDraftCharges((cur) => ({ ...cur, lessOther })); setDraftTax(null); }} />
            </>
          )}
          <InfoBox label="Total Taxable Amount" htmlFor="line-info-total-taxable" value={preview.totalTaxable} />
        </div>
        {viewAddTax && (
          <div className="grid gap-4 md:grid-cols-5">
            <InfoTaxField
              label="CGST (Central Tax)"
              htmlFor="line-info-cgst"
              value={cgstValue}
              editable={!readOnly && cgstOpen}
              onEnable={readOnly ? undefined : () => setCgstOpen(true)}
              onChange={(cgst) => setDraftTax({ cgst, sgst: cgst, igst: viewTaxEdit?.igst ?? tax.igst })}
            />
            <InfoTaxField label="SGST (State Tax)" htmlFor="line-info-sgst" value={sgstValue} editable={false} />
            <InfoTaxField
              label="IGST (Integrated Tax)"
              htmlFor="line-info-igst"
              value={igstValue}
              editable={!readOnly && igstOpen}
              onEnable={readOnly ? undefined : () => setIgstOpen(true)}
              onChange={(igst) => setDraftTax({ cgst: viewTaxEdit?.cgst ?? tax.cgst, sgst: viewTaxEdit?.sgst ?? tax.sgst, igst })}
            />
            <InfoBox label="Total Tax" htmlFor="line-info-total-tax" value={tax.totalTax} />
            <InfoBox label="Grand Total Amount" htmlFor="line-info-grand-total" value={tax.grandTotal} />
          </div>
        )}
        <div className="flex items-center gap-2">
          <span className="text-sm font-medium">Add Tax</span>
          <Switch
            size="sm"
            checked={viewAddTax}
            disabled={readOnly}
            aria-label="Add Tax"
            onCheckedChange={(next) => { if (readOnly) return; setDraftAddTax(next); if (!next) { setDraftTax(null); setCgstOpen(false); setIgstOpen(false); } }}
          />
        </div>
        {!readOnly && (
          <div className="flex justify-end gap-3 pt-2">
            <Button type="button" variant="primary" onClick={() => { onDiscount?.(zeroAmount(draftDiscount) ? "" : draftDiscount); onCharges({ addAmount: zeroAmount(draftCharges.addAmount) ? "0.00" : draftCharges.addAmount, addAmount2: zeroAmount(draftCharges.addAmount2) ? "0.00" : draftCharges.addAmount2, lessAmount: zeroAmount(draftCharges.lessAmount) ? "0.00" : draftCharges.lessAmount, lessOther: zeroAmount(draftCharges.lessOther) ? "0.00" : draftCharges.lessOther }); onAddTax(draftAddTax); onTaxEdit(draftAddTax ? draftTax : null); setOpen(false); }}>
              Save
            </Button>
            <Button type="button" className="bg-[#f26b4d] text-white hover:bg-[#e45d40]" onClick={() => setOpen(false)}>
              Close
            </Button>
            <Button type="button" className="bg-[#1f9d4a] text-white hover:bg-[#18853e]" onClick={() => { setDraftDiscount("0.00"); setDraftCharges({ addAmount: "0.00", addAmount2: "0.00", lessAmount: "0.00", lessOther: "0.00" }); setDraftAddTax(true); setDraftTax(null); setCgstOpen(false); setIgstOpen(false); }}>
              Clear
            </Button>
          </div>
        )}
      </div>
    </>
  );
  return (
    <>
      <span
        className="ml-auto inline-flex"
        onMouseEnter={() => { if (!open) setHover(true); }}
        onMouseLeave={() => setHover(false)}
      >
        <Button type="button" variant="outline" size="sm" className="h-9" aria-label="Info" onClick={openDialog}>
          Info
        </Button>
      </span>
      {hover && !open && (
        <div role="tooltip" aria-label="Info preview" className="pointer-events-none fixed left-1/2 top-[12vh] z-50 max-h-[76vh] w-[calc(100%-2rem)] max-w-5xl -translate-x-1/2 overflow-y-auto rounded-xl border bg-popover shadow-2xl">
          {panel(true)}
        </div>
      )}
      {open && (
        <Dialog open onOpenChange={(next) => { if (!next) setOpen(false); }}>
          <DialogContent title="Info" description="Line tax details and entry" className="max-h-[76vh] max-w-5xl overflow-y-auto">
            {panel(false)}
          </DialogContent>
        </Dialog>
      )}
    </>
  );
}

/** Blank or zero discount shows as a dash, like an empty alternate quantity. */
function lineTax(a: LineAmounts) {
  return a.cgst + a.sgst + a.igst;
}

function shownDiscount(s: string) {
  const n = parseFixed(s || "0", 2);
  return n && n > BigInt(0) ? trimZeros(s) : "—";
}

function sumFixed(values: string[], scale: number) {
  let total = BigInt(0);
  let any = false;
  for (const v of values) {
    const n = parseFixed(v, scale);
    if (n === null) continue;
    total += n;
    any = true;
  }
  return any ? trimZeros(formatFixed(total, scale)) : "—";
}

