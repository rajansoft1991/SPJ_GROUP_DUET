import { TD, TH } from "@/components/ui/controls";
import type { UnitQty } from "@/lib/documents";
import { formatIST } from "@/lib/utils";

/*
 * DUET-FIX 11 (COMMON-05): the columns the voucher View Lists share. Quantity is added up per unit
 * by the server and never converted (10 BAG and 5 KG stay two figures). "Changed" shows who last
 * edited the document; a document never edited after it was made shows that, never a made-up name.
 */

export type { UnitQty };

/** "3 BOX, 1.5 NOS": exact quantities without trailing zeros, one figure per unit. */
export function formatQty(q: UnitQty[] | undefined): string {
  return (q ?? [])
    .map(
      (x) =>
        `${x.qty.includes(".") ? x.qty.replace(/\.?0+$/, "") : x.qty} ${x.unit}`,
    )
    .join(", ");
}

export function QtyHead() {
  return <TH className="text-right">Qty</TH>;
}

export function QtyCell({ quantity }: { quantity: UnitQty[] | undefined }) {
  return (
    <TD className="text-right text-[0.8125rem] whitespace-nowrap tabular-nums">
      {(quantity ?? []).map((x) => (
        <div key={x.unit}>{formatQty([x])}</div>
      ))}
    </TD>
  );
}

export function ChangedHead() {
  return <TH>Last changed</TH>;
}

export function ChangedCell({
  by,
  at,
  createdBy,
  createdAt,
}: {
  by?: string | null;
  at?: string | null;
  createdBy?: string | null;
  createdAt?: string | null;
}) {
  const name = by || createdBy;
  const when = by ? at : createdAt;
  return (
    <TD className="text-[0.8125rem]">
      {name ? (
        <>
          <div>{name}</div>
          <div className="text-[0.75rem] text-muted-foreground">
            {by ? formatIST(when) : `Created ${formatIST(when)}`}
          </div>
        </>
      ) : (
        <span className="text-muted-foreground">Not changed</span>
      )}
    </TD>
  );
}
