"use client";

import { BillingOffDialog } from "@/components/documents/billing-switch";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import {
  ChevronLeft,
  ChevronRight,
  History,
  Link2,
  Package,
  Pencil,
  Plus,
  Ruler,
  ScanBarcode,
  Tags,
} from "lucide-react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import {
  CATALOGUE_PAGE_SIZE,
  PRODUCT_ACTION,
  PRODUCT_CODE_TYPE,
  entryCodeProblem,
  productChanges,
  useMasters,
  useMastersCall,
  type LinkReviewItem,
  type MasterRights,
  type Product,
  type ProductChoices,
  type ProductAttributeChoice,
  type ProductAttributeDef,
  type ProductCode,
  type ProductCodesResponse,
  type ProductUnit,
  type ProductUnitsResponse,
  type ProductsResponse,
  type UnitHistoryEntry,
} from "@/lib/masters";
import { Button } from "@/components/ui/button";
import {
  ConfirmDialog,
  EmptyState,
  FormDialog,
  Select,
  Table,
  TD,
  TH,
  THead,
  TR,
} from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { ListDateFilter } from "@/components/documents/list-dates";
import { resolveListDates } from "@/lib/list-dates";
import {
  Loaded,
  Segmented,
  fieldErrors,
  formError,
} from "@/components/admin/shared";
import { rightsLabel } from "./dashboard";
import { MasterPage } from "./frame";
import { useMasterScope } from "./scope";

/**
 * PM-01 Product Master: one product list for every company of the group. A product's name, kind,
 * HSN, GST rate and unit are set once at the group; each company links its own items to products
 * from the review list, one at a time. Nothing is linked by a name match.
 */
export function ProductsView() {
  const { href } = useMasterScope();
  return (
    <MasterPage
      resource="master.product"
      title="Products"
      description="One product list for the group. Name, HSN, GST and unit are set here once; each company links its own items."
      crumbs={[
        { label: "Master Dashboard", href: href("masters") },
        { label: "Products" },
      ]}
    >
      <ProductsBody />
    </MasterPage>
  );
}

type Tab = "products" | "attributes" | "link";

function ProductsBody() {
  const { inCompany } = useMasterScope();
  const [tab, setTab] = useState<Tab>("products");
  if (!inCompany) return <ProductList />;
  return (
    <div className="space-y-4">
      <Segmented
        label="Products view"
        value={tab}
        onChange={setTab}
        options={[
          { value: "products", label: "Products" },
          { value: "attributes", label: "Attributes" },
          { value: "link", label: "Link this company's items" },
        ]}
      />
      {tab === "products" ? (
        <ProductList />
      ) : tab === "attributes" ? (
        <AttributeList />
      ) : (
        <LinkReview />
      )}
    </div>
  );
}

function ProductList() {
  const [status, setStatus] = useState<"active" | "inactive" | "all">("active");
  const [approval, setApproval] = useState<"" | "pending">("");
  const [q, setQ] = useState("");
  const [page, setPage] = useState(1);
  const [range, setRange] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const dates = resolveListDates({ range, from, to });
  const params = new URLSearchParams({
    status,
    approval,
    q: q.trim(),
    page: String(page),
    pageSize: String(CATALOGUE_PAGE_SIZE),
    from: dates.from,
    to: dates.to,
  });
  const query = useMasters<ProductsResponse>(`products?${params}`);
  const [editing, setEditing] = useState<Product | "new" | null>(null);
  const [switching, setSwitching] = useState<Product | null>(null);
  const [history, setHistory] = useState<Product | null>(null);
  const [units, setUnits] = useState<{
    product: Product;
    canEdit: boolean;
  } | null>(null);
  const [codes, setCodes] = useState<{
    product: Product;
    canEdit: boolean;
  } | null>(null);
  const [attrs, setAttrs] = useState<{
    product: Product;
    canEdit: boolean;
  } | null>(null);
  const [deciding, setDeciding] = useState<{
    product: Product;
    approve: boolean;
  } | null>(null);
  const resubmit = useResubmit();
  // DUET-FIX 14: Product Stop Billing, group-wide, with a reason when it is turned on.
  const [stopping, setStopping] = useState<Product | null>(null);
  const { call: billingCall, refresh: billingRefresh } = useMastersCall();
  const billing = useMutation({
    mutationFn: ({
      p,
      stop,
      reason,
    }: {
      p: Product;
      stop: boolean;
      reason?: string;
    }) =>
      billingCall(`products/${p.id}/billing`, "PUT", {
        stopBilling: stop,
        reason: reason ?? "",
      }),
    onSuccess: (_, v) => {
      toast.success(
        v.stop
          ? `Billing of ${v.p.code} is stopped in every company.`
          : `${v.p.code} can be billed again.`,
      );
      setStopping(null);
      billingRefresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <Segmented
            label="Which products"
            value={status}
            onChange={(v) => {
              setStatus(v);
              setPage(1);
            }}
            options={[
              { value: "active", label: "Active" },
              { value: "inactive", label: "Inactive" },
              { value: "all", label: "All" },
            ]}
          />
          <Segmented
            label="Approval"
            value={approval}
            onChange={(v) => {
              setApproval(v);
              setPage(1);
            }}
            options={[
              { value: "", label: "Any approval" },
              { value: "pending", label: "Waiting for approval" },
            ]}
          />
          <Input
            type="search"
            aria-label="Search products"
            placeholder="Search code, name or HSN"
            className="h-8 w-56"
            maxLength={60}
            value={q}
            onChange={(e) => {
              setQ(e.target.value);
              setPage(1);
            }}
          />
          <ListDateFilter
            range={range}
            from={from}
            to={to}
            onChange={(next) => {
              setRange(next.range);
              setFrom(next.from);
              setTo(next.to);
              setPage(1);
            }}
          />
        </div>
        {query.data?.can.create && (
          <Button onClick={() => setEditing("new")}>
            <Plus />
            Add product
          </Button>
        )}
      </div>
      <Loaded query={query}>
        {(d) => (
          <>
            <p
              className="text-[0.8125rem] text-muted-foreground"
              data-testid="product-rights"
            >
              {rightsLabel(d.can)}
              {!d.can.create &&
                !d.can.edit &&
                ". Adding or changing a product needs the right given at the group."}
            </p>
            <Card className="overflow-hidden">
              {d.products.length === 0 ? (
                <EmptyState icon={<Package />} title="No products here">
                  {q.trim()
                    ? "No product matches the search."
                    : "The list is empty."}
                </EmptyState>
              ) : (
                <Table>
                  <THead>
                    <tr>
                      <TH className="w-32">Code</TH>
                      <TH>Name</TH>
                      <TH>HSN · GST · Unit</TH>
                      <TH>Classification</TH>
                      <TH className="text-right">Linked items</TH>
                      <TH>Status</TH>
                      <TH className="w-48">
                        <span className="sr-only">Actions</span>
                      </TH>
                    </tr>
                  </THead>
                  <tbody>
                    {d.products.map((p) => (
                      <TR key={p.id} data-product={p.code}>
                        <TD className="font-mono font-medium">{p.code}</TD>
                        <TD>
                          {p.name}
                          <div className="text-[0.8125rem] text-muted-foreground">
                            {p.kind === "service" ? "Service" : "Goods"}
                          </div>
                          {p.approval === "pending" && (
                            <div className="mt-1 text-[0.8125rem]">
                              <Badge tone="warning">Waiting for approval</Badge>
                              {p.submittedBy && (
                                <span className="text-muted-foreground">
                                  {" "}
                                  · sent by{" "}
                                  {p.submittedByYou ? "you" : p.submittedBy}
                                </span>
                              )}
                            </div>
                          )}
                          {p.stopBilling && (
                            <div className="mt-1 text-[0.8125rem]">
                              <Badge tone="danger">Billing stopped</Badge>
                              {p.stopBillingReason && (
                                <span className="text-muted-foreground">
                                  {" "}
                                  · {p.stopBillingReason}
                                </span>
                              )}
                            </div>
                          )}
                          {p.approval === "rejected" && (
                            <div className="mt-1 text-[0.8125rem]">
                              <Badge tone="danger">Rejected</Badge>
                              {p.rejectionReason && (
                                <span className="text-muted-foreground">
                                  {" "}
                                  · {p.rejectionReason}
                                </span>
                              )}
                            </div>
                          )}
                        </TD>
                        <TD className="tabular-nums">
                          {p.hsn} · {p.gstRate}% · {p.unit}
                        </TD>
                        <TD className="text-[0.8125rem]">
                          {[
                            p.productGroup,
                            p.productSubGroup,
                            p.category,
                            p.manufacturer,
                            p.packingSize,
                          ]
                            .filter(Boolean)
                            .map((r) => r!.code)
                            .join(" · ") || (
                            <span className="text-muted-foreground">
                              Not set
                            </span>
                          )}
                        </TD>
                        <TD className="text-right tabular-nums">
                          {p.linkedItems}
                          {p.locked && (
                            <div className="text-[0.8125rem] text-muted-foreground">
                              locked
                            </div>
                          )}
                        </TD>
                        <TD>
                          {p.active ? (
                            <Badge tone="success">Active</Badge>
                          ) : (
                            <Badge tone="neutral">Inactive</Badge>
                          )}
                        </TD>
                        <TD>
                          <div className="flex flex-wrap justify-end gap-1">
                            {d.canApprove &&
                              p.approval === "pending" &&
                              !p.submittedByYou && (
                                <>
                                  <Button
                                    size="sm"
                                    onClick={() =>
                                      setDeciding({ product: p, approve: true })
                                    }
                                  >
                                    Approve {p.code}
                                  </Button>
                                  <Button
                                    variant="ghost"
                                    size="sm"
                                    onClick={() =>
                                      setDeciding({
                                        product: p,
                                        approve: false,
                                      })
                                    }
                                  >
                                    Reject
                                  </Button>
                                </>
                              )}
                            {d.can.edit && p.approval === "rejected" && (
                              <Button
                                variant="ghost"
                                size="sm"
                                loading={resubmit.isPending}
                                onClick={() => resubmit.mutate(p)}
                              >
                                Send again
                              </Button>
                            )}
                            {d.can.edit && (
                              <>
                                <Button
                                  variant="ghost"
                                  size="sm"
                                  aria-label={`Edit ${p.code}`}
                                  onClick={() => setEditing(p)}
                                >
                                  <Pencil />
                                  Edit
                                </Button>
                                <Button
                                  variant="ghost"
                                  size="sm"
                                  onClick={() => setSwitching(p)}
                                >
                                  {p.active
                                    ? `Make ${p.code} inactive`
                                    : `Make ${p.code} active`}
                                </Button>
                                {p.stopBilling ? (
                                  <Button
                                    variant="ghost"
                                    size="sm"
                                    loading={billing.isPending}
                                    onClick={() =>
                                      billing.mutate({ p, stop: false })
                                    }
                                  >
                                    Allow billing of {p.code}
                                  </Button>
                                ) : (
                                  <Button
                                    variant="ghost"
                                    size="sm"
                                    onClick={() => setStopping(p)}
                                  >
                                    Stop billing of {p.code}
                                  </Button>
                                )}
                              </>
                            )}
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              aria-label={`Other units of ${p.code}`}
                              onClick={() =>
                                setUnits({ product: p, canEdit: d.can.edit })
                              }
                            >
                              <Ruler className="text-muted-foreground" />
                            </Button>
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              aria-label={`Codes of ${p.code}`}
                              onClick={() =>
                                setCodes({ product: p, canEdit: d.can.edit })
                              }
                            >
                              <ScanBarcode className="text-muted-foreground" />
                            </Button>
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              aria-label={`Attributes of ${p.code}`}
                              onClick={() =>
                                setAttrs({ product: p, canEdit: d.can.edit })
                              }
                            >
                              <Tags className="text-muted-foreground" />
                            </Button>
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              aria-label={`History of ${p.code}`}
                              onClick={() => setHistory(p)}
                            >
                              <History className="text-muted-foreground" />
                            </Button>
                          </div>
                        </TD>
                      </TR>
                    ))}
                  </tbody>
                </Table>
              )}
            </Card>
            {d.total > d.pageSize && (
              <div className="flex items-center justify-end gap-2 text-[0.8125rem] text-muted-foreground">
                Page {d.page} of {Math.ceil(d.total / d.pageSize)}
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label="Previous page"
                  disabled={page <= 1}
                  onClick={() => setPage(page - 1)}
                >
                  <ChevronLeft />
                </Button>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label="Next page"
                  disabled={page * d.pageSize >= d.total}
                  onClick={() => setPage(page + 1)}
                >
                  <ChevronRight />
                </Button>
              </div>
            )}
          </>
        )}
      </Loaded>
      {editing && (
        <ProductDialog
          product={editing === "new" ? null : editing}
          onClose={() => setEditing(null)}
        />
      )}
      {switching && (
        <SwitchDialog product={switching} onClose={() => setSwitching(null)} />
      )}
      <BillingOffDialog
        open={!!stopping}
        title={stopping ? `Stop billing of ${stopping.code}?` : ""}
        effect="No company of the group can bill this product, or change an unapproved bill that has it, until billing is allowed again."
        pending={billing.isPending}
        onCancel={() => setStopping(null)}
        onConfirm={(reason) =>
          stopping && billing.mutate({ p: stopping, stop: true, reason })
        }
      />
      {history && (
        <HistoryDialog product={history} onClose={() => setHistory(null)} />
      )}
      {units && (
        <UnitsDialog
          product={units.product}
          canEdit={units.canEdit}
          onClose={() => setUnits(null)}
        />
      )}
      {codes && (
        <CodesDialog
          product={codes.product}
          canEdit={codes.canEdit}
          onClose={() => setCodes(null)}
        />
      )}
      {attrs && (
        <ProductAttributesDialog
          product={attrs.product}
          canEdit={attrs.canEdit}
          onClose={() => setAttrs(null)}
        />
      )}
      {deciding && (
        <DecisionDialog
          product={deciding.product}
          approve={deciding.approve}
          onClose={() => setDeciding(null)}
        />
      )}
    </div>
  );
}

function changedMeanwhile(err: unknown): Product | null {
  if (
    !(err instanceof ApiError) ||
    err.status !== 409 ||
    err.code !== "changed_meanwhile"
  )
    return null;
  const d = err.details as Partial<Product> | undefined;
  return d && typeof d.version === "number" ? (d as Product) : null;
}

type Draft = {
  code: string;
  name: string;
  kind: string;
  hsn: string;
  gstRate: string;
  unit: string;
  productGroupId: string;
  productSubGroupId: string;
  categoryId: string;
  manufacturerId: string;
  packingSizeId: string;
};

const draftOf = (p: Product | null): Draft => ({
  code: p?.code ?? "",
  name: p?.name ?? "",
  kind: p?.kind ?? "goods",
  hsn: p?.hsn ?? "",
  gstRate: p?.gstRate ?? "",
  unit: p?.unit ?? "",
  productGroupId: p?.productGroup?.id ?? "",
  productSubGroupId: p?.productSubGroup?.id ?? "",
  categoryId: p?.category?.id ?? "",
  manufacturerId: p?.manufacturer?.id ?? "",
  packingSizeId: p?.packingSize?.id ?? "",
});

const FIELDS: (keyof Draft)[] = [
  "name",
  "kind",
  "hsn",
  "gstRate",
  "unit",
  "productGroupId",
  "productSubGroupId",
  "categoryId",
  "manufacturerId",
  "packingSizeId",
];

function ProductDialog({
  product,
  onClose,
}: {
  product: Product | null;
  onClose: () => void;
}) {
  const { call, refresh } = useMastersCall();
  const choices = useMasters<ProductChoices>("products/choices");
  const base = draftOf(product);
  const [draft, setDraft] = useState<Draft>(base);
  const [version, setVersion] = useState(product?.version ?? 0);
  const [tried, setTried] = useState(false);
  const [now, setNow] = useState<Product | null>(null);
  const set = (k: keyof Draft, v: string) =>
    setDraft((d) => ({
      ...d,
      [k]: v,
      ...(k === "productGroupId" ? { productSubGroupId: "" } : {}),
    }));
  const changed = FIELDS.filter((k) => draft[k].trim() !== base[k].trim());
  const codeProblem = product ? null : entryCodeProblem(draft.code, tried);
  const locked = !!product?.locked;
  const save = useMutation({
    mutationFn: () => {
      if (!product)
        return call("products", "POST", { ...draft, code: draft.code.trim() });
      const body: Record<string, unknown> = { version };
      for (const k of changed) body[k] = draft[k];
      return call<Product>(`products/${product.id}`, "PUT", body);
    },
    onSuccess: () => {
      toast.success(
        product
          ? `${product.code} saved for every company of the group.`
          : `${draft.code.trim().toUpperCase()} added for every company of the group.`,
      );
      refresh();
      onClose();
    },
    onError: (e) => {
      const current = changedMeanwhile(e);
      if (current) {
        setNow(current);
        setVersion(current.version);
        refresh();
      }
    },
  });
  const submit = () => {
    if (save.isPending) return;
    setTried(true);
    if (!product && entryCodeProblem(draft.code, true)) return;
    if (product && changed.length === 0) {
      onClose();
      return;
    }
    save.mutate();
  };
  const conflict = now && changedMeanwhile(save.error) ? now : null;
  const errors = fieldErrors(save.error);
  const general = conflict ? null : formError(save.error, ["code", ...FIELDS]);
  const c = choices.data;
  const subs = (c?.subGroups ?? []).filter(
    (s) => s.parentId === draft.productGroupId,
  );
  const keep = (
    list: { id: string; code: string; name: string }[],
    current: { id: string; code: string; name: string } | null | undefined,
  ) =>
    current && !list.some((x) => x.id === current.id)
      ? [current, ...list]
      : list;
  const select = (
    k: keyof Draft,
    label: string,
    list: { id: string; code: string; name: string }[],
    disabled = false,
  ) => (
    <Field label={label} htmlFor={`pm-${k}`} error={errors[k]}>
      <Select
        id={`pm-${k}`}
        disabled={disabled || save.isPending}
        value={draft[k]}
        onChange={(e) => set(k, e.target.value)}
      >
        <option value="">Not set</option>
        {list.map((x) => (
          <option key={x.id} value={x.id}>
            {x.code} · {x.name}
          </option>
        ))}
      </Select>
    </Field>
  );
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && !save.isPending && onClose()}
      title={product ? `Edit ${product.code}` : "Add a product"}
      description="The product is shared by every company of the group."
      footer={
        <>
          <Button variant="ghost" disabled={save.isPending} onClick={onClose}>
            Cancel
          </Button>
          <Button loading={save.isPending} onClick={submit}>
            {conflict ? "Save anyway" : product ? "Save" : "Add product"}
          </Button>
        </>
      }
    >
      <form
        className="space-y-4"
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        {conflict && (
          <Alert tone="error" title="Someone else changed this product">
            It is now {conflict.name}, {conflict.hsn} at {conflict.gstRate}% in{" "}
            {conflict.unit}. Your change was not saved. Check it, then save
            again if you still want it.
          </Alert>
        )}
        {general && <Alert tone="error">{general}</Alert>}
        {locked && (
          <Alert tone="info">
            {product!.linkedItems} company items are linked to {product!.code},
            so its name, kind, HSN, GST rate and unit can no longer change. Its
            classification can.
          </Alert>
        )}
        <Field
          label="Code"
          htmlFor="pm-code"
          error={codeProblem ?? errors.code}
          hint={
            product
              ? "The code cannot change."
              : "2 to 20 capital letters, digits, - or _. It cannot change later."
          }
        >
          <Input
            id="pm-code"
            className="font-mono uppercase"
            disabled={!!product || save.isPending}
            value={draft.code}
            onChange={(e) => set("code", e.target.value.toUpperCase())}
          />
        </Field>
        <Field label="Name" htmlFor="pm-name" error={errors.name}>
          <Input
            id="pm-name"
            maxLength={120}
            disabled={locked || save.isPending}
            value={draft.name}
            onChange={(e) => set("name", e.target.value)}
          />
        </Field>
        <div className="grid grid-cols-2 gap-3">
          <Field label="Kind" htmlFor="pm-kind" error={errors.kind}>
            <Select
              id="pm-kind"
              disabled={locked || save.isPending}
              value={draft.kind}
              onChange={(e) => set("kind", e.target.value)}
            >
              <option value="goods">Goods</option>
              <option value="service">Service</option>
            </Select>
          </Field>
          <Field
            label="HSN / SAC"
            htmlFor="pm-hsn"
            error={errors.hsn}
            hint="4, 6 or 8 digits; services start with 99."
          >
            <Input
              id="pm-hsn"
              inputMode="numeric"
              maxLength={8}
              disabled={locked || save.isPending}
              value={draft.hsn}
              onChange={(e) => set("hsn", e.target.value)}
            />
          </Field>
          <Field label="GST rate" htmlFor="pm-gstRate" error={errors.gstRate}>
            <Select
              id="pm-gstRate"
              disabled={locked || save.isPending}
              value={draft.gstRate}
              onChange={(e) => set("gstRate", e.target.value)}
            >
              <option value="">Choose a rate</option>
              {(c?.gstRates ?? []).map((r) => (
                <option key={r} value={r}>
                  {r}%
                </option>
              ))}
            </Select>
          </Field>
          <Field label="Unit of measure" htmlFor="pm-unit" error={errors.unit}>
            <Select
              id="pm-unit"
              disabled={locked || save.isPending}
              value={draft.unit}
              onChange={(e) => set("unit", e.target.value)}
            >
              <option value="">Choose a unit</option>
              {keep(
                (c?.units ?? []).map((u) => ({
                  id: u.code,
                  code: u.code,
                  name: u.name,
                })),
                product
                  ? { id: product.unit, code: product.unit, name: product.unit }
                  : null,
              ).map((u) => (
                <option key={u.id} value={u.id}>
                  {u.code} · {u.name}
                </option>
              ))}
            </Select>
          </Field>
        </div>
        <div className="grid grid-cols-2 gap-3">
          {select(
            "productGroupId",
            "Product group",
            keep(c?.productGroups ?? [], product?.productGroup),
          )}
          {select(
            "productSubGroupId",
            "Product sub-group",
            keep(
              subs,
              draft.productGroupId === base.productGroupId
                ? product?.productSubGroup
                : null,
            ),
            !draft.productGroupId,
          )}
          {select(
            "categoryId",
            "Category",
            keep(c?.categories ?? [], product?.category),
          )}
          {select(
            "manufacturerId",
            "Manufacturer",
            keep(c?.manufacturers ?? [], product?.manufacturer),
          )}
          {select(
            "packingSizeId",
            "Packing size",
            keep(c?.packingSizes ?? [], product?.packingSize),
          )}
        </div>
        <button type="submit" className="hidden" />
      </form>
    </FormDialog>
  );
}

function SwitchDialog({
  product,
  onClose,
}: {
  product: Product;
  onClose: () => void;
}) {
  const { call, refresh } = useMastersCall();
  const save = useMutation({
    mutationFn: () =>
      call<Product>(`products/${product.id}`, "PUT", {
        isActive: !product.active,
        version: product.version,
      }),
    onSuccess: () => {
      toast.success(
        product.active
          ? `${product.code} is now inactive.`
          : `${product.code} is active again.`,
      );
      refresh();
      onClose();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <ConfirmDialog
      open
      onOpenChange={(o) => !o && !save.isPending && onClose()}
      title={
        product.active
          ? `Make ${product.code} inactive?`
          : `Make ${product.code} active again?`
      }
      confirmLabel={product.active ? "Make inactive" : "Make active"}
      destructive={product.active}
      loading={save.isPending}
      onConfirm={() => save.mutate()}
    >
      {product.active ? (
        <p>
          No company item can be newly linked to {product.code}. Items already
          linked keep it, and its history stays.
        </p>
      ) : (
        <p>
          Every company of the group can link items to {product.code} again.
        </p>
      )}
    </ConfirmDialog>
  );
}

/**
 * PM-03: the other units a product is counted in, each as "1 BAG = 50 KGS". The same for every
 * company of the group. The quantity locks once an item is linked; a wrong one is made inactive.
 */
function UnitsDialog({
  product,
  canEdit,
  onClose,
}: {
  product: Product;
  canEdit: boolean;
  onClose: () => void;
}) {
  const query = useMasters<ProductUnitsResponse>(
    `products/${product.id}/units`,
  );
  const choices = useMasters<ProductChoices>("products/choices");
  const { call, refresh } = useMastersCall();
  const [unit, setUnit] = useState("");
  const [quantity, setQuantity] = useState("");
  const [editing, setEditing] = useState<{
    row: ProductUnit;
    quantity: string;
  } | null>(null);
  const reload = () => {
    query.refetch();
    refresh();
  };
  const add = useMutation({
    mutationFn: () =>
      call<ProductUnit>(`products/${product.id}/units`, "POST", {
        unit,
        quantity,
      }),
    onSuccess: (u) => {
      toast.success(`1 ${u.unit} = ${u.quantity} ${product.unit} added.`);
      setUnit("");
      setQuantity("");
      reload();
    },
  });
  const change = useMutation({
    mutationFn: (v: { row: ProductUnit; body: Record<string, unknown> }) =>
      call<ProductUnit>(`products/${product.id}/units/${v.row.id}`, "PUT", {
        ...v.body,
        version: v.row.version,
      }),
    onSuccess: () => {
      setEditing(null);
      reload();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const errors = fieldErrors(add.error);
  const general = formError(add.error, ["unit", "quantity"]);
  const others = (choices.data?.units ?? []).filter(
    (u) => u.code !== product.unit,
  );
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Other units of ${product.code}`}
      description={`${product.name} is counted in ${product.unit}. Each other unit says how much ${product.unit} one of it holds, the same in every company.`}
      footer={
        <Button variant="ghost" onClick={onClose}>
          Close
        </Button>
      }
    >
      <Loaded query={query} rows={2}>
        {(d) => (
          <div className="space-y-4">
            {d.units.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                No other unit yet.
              </p>
            ) : (
              <ul
                className="divide-y rounded-lg border text-sm"
                aria-label="Other units"
              >
                {d.units.map((u) => (
                  <li
                    key={u.id}
                    className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
                    data-unit={u.unit}
                  >
                    {editing?.row.id === u.id ? (
                      <form
                        className="flex items-center gap-2"
                        onSubmit={(e) => {
                          e.preventDefault();
                          change.mutate({
                            row: u,
                            body: { quantity: editing.quantity },
                          });
                        }}
                      >
                        <span>1 {u.unit} =</span>
                        <Input
                          aria-label={`Quantity of ${product.unit} in 1 ${u.unit}`}
                          inputMode="decimal"
                          className="h-8 w-28 text-right tabular-nums"
                          value={editing.quantity}
                          onChange={(e) =>
                            setEditing({ row: u, quantity: e.target.value })
                          }
                        />
                        <span>{product.unit}</span>
                        <Button
                          type="submit"
                          size="sm"
                          loading={change.isPending}
                        >
                          Save
                        </Button>
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          onClick={() => setEditing(null)}
                        >
                          Cancel
                        </Button>
                      </form>
                    ) : (
                      <span className={u.active ? "" : "text-muted-foreground"}>
                        1 {u.unit} ={" "}
                        <span className="tabular-nums">{u.quantity}</span>{" "}
                        {product.unit}
                        <span className="text-muted-foreground">
                          {" "}
                          · {u.unitName}
                        </span>
                        {!u.active && (
                          <Badge tone="neutral" className="ml-2">
                            Inactive
                          </Badge>
                        )}
                      </span>
                    )}
                    {canEdit && editing?.row.id !== u.id && (
                      <div className="flex gap-1">
                        {!d.locked && u.active && (
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() =>
                              setEditing({ row: u, quantity: u.quantity })
                            }
                          >
                            Change
                          </Button>
                        )}
                        <Button
                          variant="ghost"
                          size="sm"
                          onClick={() =>
                            change.mutate({
                              row: u,
                              body: { isActive: !u.active },
                            })
                          }
                        >
                          {u.active
                            ? `Make ${u.unit} inactive`
                            : `Make ${u.unit} active`}
                        </Button>
                      </div>
                    )}
                  </li>
                ))}
              </ul>
            )}
            {d.locked && (
              <p className="text-[0.8125rem] text-muted-foreground">
                Items are linked to {product.code}, so a quantity can no longer
                change. Make a wrong one inactive.
              </p>
            )}
            {canEdit && (
              <form
                className="space-y-3 rounded-lg border p-3"
                onSubmit={(e) => {
                  e.preventDefault();
                  add.mutate();
                }}
              >
                {general && <Alert tone="error">{general}</Alert>}
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field
                    label="Other unit"
                    htmlFor="pu-unit"
                    error={errors.unit}
                  >
                    <Select
                      id="pu-unit"
                      value={unit}
                      aria-invalid={!!errors.unit}
                      onChange={(e) => setUnit(e.target.value)}
                    >
                      <option value="">Choose…</option>
                      {others.map((u) => (
                        <option key={u.code} value={u.code}>
                          {u.code} · {u.name}
                        </option>
                      ))}
                    </Select>
                  </Field>
                  <Field
                    label={`${product.unit} in 1 ${unit || "unit"}`}
                    htmlFor="pu-qty"
                    error={errors.quantity}
                    hint="Exact, up to 6 decimals."
                  >
                    <Input
                      id="pu-qty"
                      inputMode="decimal"
                      className="text-right tabular-nums"
                      placeholder="50"
                      value={quantity}
                      aria-invalid={!!errors.quantity}
                      onChange={(e) => setQuantity(e.target.value)}
                    />
                  </Field>
                </div>
                <Button type="submit" loading={add.isPending}>
                  <Plus />
                  Add unit
                </Button>
              </form>
            )}
          </div>
        )}
      </Loaded>
    </FormDialog>
  );
}

/**
 * PM-04: barcodes and the codes others use for a product. A code belongs to one product of the group
 * for its kind and never changes; a wrong one is made inactive.
 */
function CodesDialog({
  product,
  canEdit,
  onClose,
}: {
  product: Product;
  canEdit: boolean;
  onClose: () => void;
}) {
  const query = useMasters<ProductCodesResponse>(
    `products/${product.id}/codes`,
  );
  const { call, refresh } = useMastersCall();
  const [type, setType] = useState("barcode");
  const [code, setCode] = useState("");
  const [unit, setUnit] = useState("");
  const [source, setSource] = useState("");
  const reload = () => {
    query.refetch();
    refresh();
  };
  const add = useMutation({
    mutationFn: () =>
      call<ProductCode>(`products/${product.id}/codes`, "POST", {
        type,
        code,
        unit,
        source,
      }),
    onSuccess: (c) => {
      toast.success(`${PRODUCT_CODE_TYPE[c.type] ?? c.type} ${c.code} added.`);
      setCode("");
      setSource("");
      reload();
    },
  });
  const change = useMutation({
    mutationFn: (c: ProductCode) =>
      call<ProductCode>(`products/${product.id}/codes/${c.id}`, "PUT", {
        isActive: !c.active,
        version: c.version,
      }),
    onSuccess: reload,
    onError: (e) => toast.error(errorMessage(e)),
  });
  const errors = fieldErrors(add.error);
  const general = formError(add.error, ["type", "code", "unit", "source"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Codes of ${product.code}`}
      description="Barcodes and the codes suppliers, oil companies or MFMS use for this product. The same in every company of the group."
      footer={
        <Button variant="ghost" onClick={onClose}>
          Close
        </Button>
      }
    >
      <Loaded query={query} rows={2}>
        {(d) => (
          <div className="space-y-4">
            {d.codes.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                No other code yet.
              </p>
            ) : (
              <ul
                className="divide-y rounded-lg border text-sm"
                aria-label="Codes"
              >
                {d.codes.map((c) => (
                  <li
                    key={c.id}
                    className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
                    data-code={c.code}
                  >
                    <span className={c.active ? "" : "text-muted-foreground"}>
                      <span className="text-muted-foreground">
                        {PRODUCT_CODE_TYPE[c.type] ?? c.type}
                      </span>{" "}
                      <code>{c.code}</code>
                      <span className="text-muted-foreground">
                        {" "}
                        · per {c.unit ?? d.unit}
                        {c.source ? ` · ${c.source}` : ""}
                      </span>
                      {!c.active && (
                        <Badge tone="neutral" className="ml-2">
                          Inactive
                        </Badge>
                      )}
                    </span>
                    {canEdit && (
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => change.mutate(c)}
                      >
                        {c.active
                          ? `Make ${c.code} inactive`
                          : `Make ${c.code} active`}
                      </Button>
                    )}
                  </li>
                ))}
              </ul>
            )}
            {canEdit && (
              <form
                className="space-y-3 rounded-lg border p-3"
                onSubmit={(e) => {
                  e.preventDefault();
                  add.mutate();
                }}
              >
                {general && <Alert tone="error">{general}</Alert>}
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field
                    label="Kind of code"
                    htmlFor="pc-type"
                    error={errors.type}
                  >
                    <Select
                      id="pc-type"
                      value={type}
                      onChange={(e) => setType(e.target.value)}
                    >
                      {d.types.map((t) => (
                        <option key={t} value={t}>
                          {PRODUCT_CODE_TYPE[t] ?? t}
                        </option>
                      ))}
                    </Select>
                  </Field>
                  <Field
                    label="Code"
                    htmlFor="pc-code"
                    error={errors.code}
                    hint="Letters, digits and . / _ -"
                  >
                    <Input
                      id="pc-code"
                      required
                      maxLength={40}
                      className="font-mono uppercase"
                      value={code}
                      aria-invalid={!!errors.code}
                      onChange={(e) => setCode(e.target.value.toUpperCase())}
                    />
                  </Field>
                  <Field
                    label="Unit it means"
                    htmlFor="pc-unit"
                    error={errors.unit}
                  >
                    <Select
                      id="pc-unit"
                      value={unit}
                      onChange={(e) => setUnit(e.target.value)}
                    >
                      {d.units.map((u, i) => (
                        <option key={u} value={i === 0 ? "" : u}>
                          {u}
                        </option>
                      ))}
                    </Select>
                  </Field>
                  <Field
                    label="Source"
                    htmlFor="pc-source"
                    error={errors.source}
                    hint="Optional, like the supplier's name."
                  >
                    <Input
                      id="pc-source"
                      maxLength={60}
                      value={source}
                      onChange={(e) => setSource(e.target.value)}
                    />
                  </Field>
                </div>
                <Button type="submit" loading={add.isPending}>
                  <Plus />
                  Add code
                </Button>
              </form>
            )}
          </div>
        )}
      </Loaded>
    </FormDialog>
  );
}

/**
 * PM-05: the group's product attributes (grade, variety, quality), each with its list of values, for
 * every product or only one product category.
 */
function AttributeList() {
  const query = useMasters<{
    attributes: ProductAttributeDef[];
    can: MasterRights;
  }>("products/attributes");
  const [editing, setEditing] = useState<ProductAttributeDef | "new" | null>(
    null,
  );
  return (
    <div className="space-y-4">
      <Loaded query={query} rows={3}>
        {(d) => (
          <>
            {d.can.create && (
              <div className="flex justify-end">
                <Button onClick={() => setEditing("new")}>
                  <Plus />
                  Add attribute
                </Button>
              </div>
            )}
            <Card className="overflow-hidden">
              {d.attributes.length === 0 ? (
                <EmptyState icon={<Tags />} title="No attributes yet">
                  Add one, like Grade with 43 and 53, so products are not copied
                  for each grade.
                </EmptyState>
              ) : (
                <Table>
                  <THead>
                    <tr>
                      <TH>Attribute</TH>
                      <TH>For</TH>
                      <TH>Values</TH>
                      <TH>Status</TH>
                      <TH className="w-12">
                        <span className="sr-only">Edit</span>
                      </TH>
                    </tr>
                  </THead>
                  <tbody>
                    {d.attributes.map((a) => (
                      <TR key={a.id} data-attribute={a.code}>
                        <TD>
                          <div className="font-medium">{a.name}</div>
                          <code className="text-[0.75rem] text-muted-foreground">
                            {a.code}
                          </code>
                        </TD>
                        <TD>
                          {a.category ? a.category.name : "Every product"}
                        </TD>
                        <TD className="text-[0.8125rem]">
                          {a.values.map((v, i) => (
                            <span
                              key={v.id}
                              className={
                                v.active
                                  ? ""
                                  : "text-muted-foreground line-through"
                              }
                            >
                              {i > 0 ? ", " : ""}
                              {v.value}
                            </span>
                          ))}
                        </TD>
                        <TD>
                          {a.active ? (
                            <Badge tone="success">Active</Badge>
                          ) : (
                            <Badge tone="neutral">Inactive</Badge>
                          )}
                        </TD>
                        <TD>
                          {d.can.edit && (
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              aria-label={`Edit ${a.code}`}
                              onClick={() => setEditing(a)}
                            >
                              <Pencil className="text-muted-foreground" />
                            </Button>
                          )}
                        </TD>
                      </TR>
                    ))}
                  </tbody>
                </Table>
              )}
            </Card>
          </>
        )}
      </Loaded>
      {editing && (
        <AttributeDialog
          attribute={editing === "new" ? null : editing}
          onClose={() => setEditing(null)}
        />
      )}
    </div>
  );
}

function AttributeDialog({
  attribute,
  onClose,
}: {
  attribute: ProductAttributeDef | null;
  onClose: () => void;
}) {
  const { call, refresh } = useMastersCall();
  const choices = useMasters<ProductChoices>("products/choices");
  const [code, setCode] = useState(attribute?.code ?? "");
  const [name, setName] = useState(attribute?.name ?? "");
  const [categoryId, setCategoryId] = useState(attribute?.category?.id ?? "");
  const [values, setValues] = useState("");
  const [active, setActive] = useState(attribute?.active ?? true);
  const list = values
    .split(/[\n,]/)
    .map((v) => v.trim())
    .filter(Boolean);
  const save = useMutation({
    mutationFn: () =>
      attribute
        ? call<ProductAttributeDef>(
            `products/attributes/${attribute.id}`,
            "PUT",
            {
              name,
              categoryId,
              values: list,
              isActive: active,
              version: attribute.version,
            },
          )
        : call<ProductAttributeDef>("products/attributes", "POST", {
            code,
            name,
            categoryId,
            values: list,
          }),
    onSuccess: (a) => {
      toast.success(attribute ? `${a.code} saved.` : `${a.code} added.`);
      refresh();
      onClose();
    },
  });
  const toggle = useMutation({
    mutationFn: (v: { id: string; active: boolean }) =>
      call<ProductAttributeDef>(
        `products/attributes/${attribute?.id}/values/${v.id}`,
        "PUT",
        { isActive: !v.active },
      ),
    onSuccess: () => {
      refresh();
      onClose();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, [
    "code",
    "name",
    "categoryId",
    "values",
  ]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={attribute ? `Edit ${attribute.code}` : "Add an attribute"}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="attr-form" type="submit" loading={save.isPending}>
            {attribute ? "Save" : "Add attribute"}
          </Button>
        </>
      }
    >
      <form
        id="attr-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <div className="grid gap-4 sm:grid-cols-[9rem_minmax(0,1fr)]">
          <Field
            label="Code"
            htmlFor="at-code"
            error={errors.code}
            hint={attribute ? "Fixed" : undefined}
          >
            <Input
              id="at-code"
              className="font-mono uppercase"
              maxLength={20}
              disabled={!!attribute}
              value={code}
              onChange={(e) => setCode(e.target.value.toUpperCase())}
            />
          </Field>
          <Field label="Name" htmlFor="at-name" error={errors.name}>
            <Input
              id="at-name"
              maxLength={60}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </Field>
        </div>
        <Field
          label="For"
          htmlFor="at-cat"
          error={errors.categoryId}
          hint="Every product, or only the products of one category."
        >
          <Select
            id="at-cat"
            value={categoryId}
            onChange={(e) => setCategoryId(e.target.value)}
          >
            <option value="">Every product</option>
            {(choices.data?.categories ?? []).map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </Select>
        </Field>
        {attribute && attribute.values.length > 0 && (
          <ul
            className="divide-y rounded-lg border text-sm"
            aria-label="Values"
          >
            {attribute.values.map((v) => (
              <li
                key={v.id}
                className="flex items-center justify-between gap-2 px-3 py-1.5"
              >
                <span className={v.active ? "" : "text-muted-foreground"}>
                  {v.value}
                </span>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={() => toggle.mutate(v)}
                >
                  {v.active
                    ? `Make ${v.value} inactive`
                    : `Make ${v.value} active`}
                </Button>
              </li>
            ))}
          </ul>
        )}
        <Field
          label={attribute ? "Values to add" : "Values"}
          htmlFor="at-values"
          error={errors.values}
          hint="One per line or separated by commas."
        >
          <textarea
            id="at-values"
            rows={3}
            className="w-full rounded-md border bg-transparent px-3 py-2 text-sm"
            value={values}
            onChange={(e) => setValues(e.target.value)}
          />
        </Field>
        {attribute && (
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={active}
              onChange={(e) => setActive(e.target.checked)}
            />
            Active
          </label>
        )}
      </form>
    </FormDialog>
  );
}

/** PM-05: one product's value of each attribute that applies to it. */
function ProductAttributesDialog({
  product,
  canEdit,
  onClose,
}: {
  product: Product;
  canEdit: boolean;
  onClose: () => void;
}) {
  const query = useMasters<{ attributes: ProductAttributeChoice[] }>(
    `products/${product.id}/attributes`,
  );
  const { call, refresh } = useMastersCall();
  const [picked, setPicked] = useState<Record<string, string>>({});
  const save = useMutation({
    mutationFn: () =>
      call<{ attributes: ProductAttributeChoice[] }>(
        `products/${product.id}/attributes`,
        "PUT",
        { values: picked },
      ),
    onSuccess: () => {
      toast.success(`Attributes of ${product.code} saved.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(
    save.error,
    Object.keys(picked).map((k) => `values.${k}`),
  );
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Attributes of ${product.code}`}
      description="The same for every company of the group."
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {canEdit ? "Cancel" : "Close"}
          </Button>
          {canEdit && (
            <Button
              form="pattr-form"
              type="submit"
              disabled={Object.keys(picked).length === 0}
              loading={save.isPending}
            >
              Save
            </Button>
          )}
        </>
      }
    >
      <Loaded query={query} rows={2}>
        {(d) =>
          d.attributes.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              No attribute applies to this product yet. Add one on the
              Attributes tab.
            </p>
          ) : (
            <form
              id="pattr-form"
              className="space-y-3"
              onSubmit={(e) => {
                e.preventDefault();
                save.mutate();
              }}
            >
              {general && <Alert tone="error">{general}</Alert>}
              {d.attributes.map((pa) => (
                <Field
                  key={pa.attribute.id}
                  label={pa.attribute.name}
                  htmlFor={`pa-${pa.attribute.id}`}
                  error={errors[`values.${pa.attribute.id}`]}
                >
                  <Select
                    id={`pa-${pa.attribute.id}`}
                    disabled={!canEdit}
                    value={picked[pa.attribute.id] ?? pa.valueId ?? ""}
                    onChange={(e) =>
                      setPicked((p) => ({
                        ...p,
                        [pa.attribute.id]: e.target.value,
                      }))
                    }
                  >
                    <option value="">None</option>
                    {pa.attribute.values
                      .filter((v) => v.active || v.id === pa.valueId)
                      .map((v) => (
                        <option key={v.id} value={v.id}>
                          {v.value}
                        </option>
                      ))}
                  </Select>
                </Field>
              ))}
            </form>
          )
        }
      </Loaded>
    </FormDialog>
  );
}

/** PM-06: send a rejected product for approval again, unchanged. */
function useResubmit() {
  const { call, refresh } = useMastersCall();
  return useMutation({
    mutationFn: (p: Product) =>
      call<Product>(`products/${p.id}/submit`, "POST", { version: p.version }),
    onSuccess: (p) => {
      toast.success(`${p.code} sent for approval again.`);
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
}

/** PM-06: a master approver approves a product, or rejects it with a reason for the person who sent it. */
function DecisionDialog({
  product,
  approve,
  onClose,
}: {
  product: Product;
  approve: boolean;
  onClose: () => void;
}) {
  const { call, refresh } = useMastersCall();
  const [reason, setReason] = useState("");
  const decide = useMutation({
    mutationFn: () =>
      call<Product>(
        `products/${product.id}/${approve ? "approve" : "reject"}`,
        "POST",
        { version: product.version, reason },
      ),
    onSuccess: () => {
      toast.success(
        approve ? `${product.code} approved.` : `${product.code} rejected.`,
      );
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(decide.error);
  const general = formError(decide.error, ["reason"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && !decide.isPending && onClose()}
      title={approve ? `Approve ${product.code}?` : `Reject ${product.code}?`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button
            form="decide-form"
            type="submit"
            variant={approve ? "primary" : "destructive"}
            loading={decide.isPending}
          >
            {approve ? "Approve" : "Reject"}
          </Button>
        </>
      }
    >
      <form
        id="decide-form"
        className="space-y-3 text-sm"
        onSubmit={(e) => {
          e.preventDefault();
          decide.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <p>
          {product.name} · {product.kind === "service" ? "SAC" : "HSN"}{" "}
          {product.hsn} · GST {product.gstRate}% · {product.unit}
        </p>
        {approve ? (
          <p className="text-muted-foreground">
            Once approved, every company of the group can link its items to{" "}
            {product.code}.
          </p>
        ) : (
          <Field
            label="Reason"
            htmlFor="decide-reason"
            error={errors.reason}
            hint="The person who sent it sees this."
          >
            <Input
              id="decide-reason"
              maxLength={200}
              value={reason}
              onChange={(e) => setReason(e.target.value)}
            />
          </Field>
        )}
      </form>
    </FormDialog>
  );
}

function HistoryDialog({
  product,
  onClose,
}: {
  product: Product;
  onClose: () => void;
}) {
  const query = useMasters<{ history: UnitHistoryEntry[] }>(
    `products/${product.id}/history`,
  );
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`History of ${product.code}`}
      description="Changes made from any company of the group, newest first."
      footer={
        <Button variant="ghost" onClick={onClose}>
          Close
        </Button>
      }
    >
      <Loaded query={query} rows={3}>
        {(d) =>
          d.history.length === 0 ? (
            <p className="text-sm text-muted-foreground">No changes yet.</p>
          ) : (
            <ul className="space-y-3 text-sm">
              {d.history.map((e, i) => (
                <li key={i} className="space-y-0.5">
                  <div className="font-medium">
                    {PRODUCT_ACTION[e.action] ?? e.action}{" "}
                    <span className="font-normal">
                      {productChanges(e.action, e.details).join(", ")}
                    </span>
                  </div>
                  <div className="text-[0.8125rem] text-muted-foreground">
                    {new Intl.DateTimeFormat(undefined, {
                      dateStyle: "medium",
                      timeStyle: "short",
                    }).format(new Date(e.at))}
                    {e.userName ? ` · ${e.userName}` : ""}
                    {e.company ? ` · from ${e.company}` : ""}
                  </div>
                </li>
              ))}
            </ul>
          )
        }
      </Loaded>
    </FormDialog>
  );
}

/**
 * This company's items that are not linked yet, each with the group's products of the same kind,
 * HSN, GST rate and unit. A person picks the product and links; the item then takes its name. A product
 * whose name matches is only marked, never chosen for the person.
 */
function LinkReview() {
  const [q, setQ] = useState("");
  const query = useMasters<{
    items: LinkReviewItem[];
    total: number;
    canLink: boolean;
  }>(`products/link-review?q=${encodeURIComponent(q.trim())}`);
  const [linking, setLinking] = useState<{
    item: LinkReviewItem;
    productId: string;
  } | null>(null);
  const [picked, setPicked] = useState<Record<string, string>>({});
  return (
    <div className="space-y-4">
      <Input
        type="search"
        aria-label="Search items"
        placeholder="Search item code or name"
        className="h-8 w-56"
        maxLength={60}
        value={q}
        onChange={(e) => setQ(e.target.value)}
      />
      <Loaded query={query}>
        {(d) => (
          <>
            <p className="text-[0.8125rem] text-muted-foreground">
              {d.total} items of this company are not linked. A product is
              offered only when its kind, HSN, GST rate and unit equal the
              item&apos;s.
              {!d.canLink &&
                " Linking needs the right to edit this company's items."}
            </p>
            <Card className="overflow-hidden">
              {d.items.length === 0 ? (
                <EmptyState icon={<Link2 />} title="Nothing to link">
                  Every active item of this company is linked.
                </EmptyState>
              ) : (
                <Table>
                  <THead>
                    <tr>
                      <TH className="w-28">Item</TH>
                      <TH>Name</TH>
                      <TH>HSN · GST · Unit</TH>
                      <TH>Product</TH>
                      <TH className="w-24">
                        <span className="sr-only">Actions</span>
                      </TH>
                    </tr>
                  </THead>
                  <tbody>
                    {d.items.map((it) => {
                      const choice = picked[it.id] ?? "";
                      return (
                        <TR key={it.id} data-item={it.code}>
                          <TD className="font-mono font-medium">{it.code}</TD>
                          <TD>{it.name}</TD>
                          <TD className="tabular-nums">
                            {it.hsn} · {it.gstRate}% · {it.unit}
                          </TD>
                          <TD>
                            {it.candidates.length === 0 ? (
                              <span className="text-[0.8125rem] text-muted-foreground">
                                No product with the same HSN, GST and unit
                              </span>
                            ) : (
                              <Select
                                aria-label={`Product for ${it.code}`}
                                value={choice}
                                onChange={(e) =>
                                  setPicked({
                                    ...picked,
                                    [it.id]: e.target.value,
                                  })
                                }
                              >
                                <option value="">Choose a product</option>
                                {it.candidates.map((c) => (
                                  <option key={c.id} value={c.id}>
                                    {c.code} · {c.name}
                                    {c.sameName ? " (same name)" : ""}
                                  </option>
                                ))}
                              </Select>
                            )}
                          </TD>
                          <TD>
                            {d.canLink && it.candidates.length > 0 && (
                              <Button
                                variant="ghost"
                                size="sm"
                                disabled={!choice}
                                onClick={() =>
                                  setLinking({ item: it, productId: choice })
                                }
                              >
                                Link
                              </Button>
                            )}
                          </TD>
                        </TR>
                      );
                    })}
                  </tbody>
                </Table>
              )}
            </Card>
          </>
        )}
      </Loaded>
      {linking && (
        <LinkDialog
          item={linking.item}
          productId={linking.productId}
          onClose={() => setLinking(null)}
        />
      )}
    </div>
  );
}

function LinkDialog({
  item,
  productId,
  onClose,
}: {
  item: LinkReviewItem;
  productId: string;
  onClose: () => void;
}) {
  const { call, refresh } = useMastersCall();
  const product = item.candidates.find((c) => c.id === productId)!;
  const save = useMutation({
    mutationFn: () =>
      call(`products/${productId}/links`, "POST", { itemId: item.id }),
    onSuccess: () => {
      toast.success(`${item.code} is linked to ${product.code}.`);
      refresh();
      onClose();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const renamed = item.name !== product.name;
  return (
    <ConfirmDialog
      open
      onOpenChange={(o) => !o && !save.isPending && onClose()}
      title={`Link ${item.code} to ${product.code}?`}
      confirmLabel="Link"
      loading={save.isPending}
      onConfirm={() => save.mutate()}
    >
      {renamed && (
        <p>
          The item is renamed from {item.name} to {product.name}.
        </p>
      )}
      <p>
        Its prices, stock and documents stay as they are. Afterwards its name,
        kind, HSN, GST rate and unit follow the product.
      </p>
    </ConfirmDialog>
  );
}
