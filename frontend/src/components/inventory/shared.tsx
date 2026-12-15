"use client";

import { ModulePage } from "@/components/documents/shared";
import type { Crumb } from "@/components/shell/page-header";
import type { DocType } from "@/lib/inventory";
import { can } from "@/lib/permissions";
import { useCompany } from "@/components/shell/context";

export { fieldErrors, formatDate, formError, Loaded, Segmented } from "@/components/admin/shared";
export { Lookup, Pager, StatusBadge, useDebounced } from "@/components/documents/shared";

/** Frame of every inventory page: needs the module and View on the resource, here or at some branch. */
export function InventoryPage(props: {
  resource: string;
  title: string;
  description?: React.ReactNode;
  crumbs?: Crumb[];
  actions?: React.ReactNode;
  children: React.ReactNode;
  /** No page header: the page draws its own. */
  bare?: boolean;
  /** An entry form: opens with View at any branch, because the form keeps its own branch. */
  entry?: boolean;
}) {
  return <ModulePage module="inventory" {...props} />;
}

/** The user may see purchase prices, cost rates and stock values (a field-level right). The API
 *  leaves them out otherwise; this only hides the empty columns. */
export function useSeesCost() {
  const { perms, branchId } = useCompany();
  return can(perms, "inventory.cost", "VIEW", branchId);
}

/** Where a stock movement's document opens. */
export const docPath: Record<DocType, (id: string) => string> = {
  "sales.invoice": (id) => `sales/invoices/${id}`,
  "purchase.bill": (id) => `purchase/bills/${id}`,
  "inventory.stock_adjustment": (id) => `inventory/adjustments/${id}`,
  "inventory.stock_transfer": (id) => `inventory/transfers/${id}`,
  "sales.credit_note": (id) => `sales/credit-notes/${id}`,
  "purchase.debit_note": (id) => `purchase/debit-notes/${id}`,
  "purchase.goods_receipt": (id) => `purchase/receipts/${id}`,
  "manufacturing.production_order": (id) => `manufacturing/production/${id}`,
  "pos.sale": (id) => `pos/sales/${id}`,
  "pos.return": (id) => `pos/returns/${id}`,
};

/** The resource whose View opens a movement's document. */
export const docResource: Record<DocType, string> = {
  "sales.invoice": "sales.invoice",
  "purchase.bill": "purchase.bill",
  "inventory.stock_adjustment": "inventory.stock_adjustment",
  "inventory.stock_transfer": "inventory.stock_transfer",
  "sales.credit_note": "sales.credit_note",
  "purchase.debit_note": "purchase.debit_note",
  "purchase.goods_receipt": "purchase.goods_receipt",
  "manufacturing.production_order": "manufacturing.production_order",
  "pos.sale": "pos.sale",
  "pos.return": "pos.sale",
};
