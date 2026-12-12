"use client";

import Link from "next/link";
import { HandCoins } from "lucide-react";
import { formatAmount, PAYMENT_STATUS_LABEL, type PaymentStatus, type Settlement } from "@/lib/documents";
import { buttonClass } from "@/components/ui/button";
import { Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { formatDate } from "@/components/admin/shared";

const tone = { unpaid: "warning", partly_paid: "primary", paid: "success" } as const;

/** The paid or part-paid badge of an approved invoice or bill. */
export function PaymentStatusBadge({ status }: { status: PaymentStatus }) {
  if (!status) return null;
  return <Badge tone={tone[status]}>{PAYMENT_STATUS_LABEL[status]}</Badge>;
}

/** What has been received against an approved invoice, or paid against a bill, and what is still owed. */
export function PaymentsCard({
  kind,
  status,
  total,
  paid,
  credited,
  balance,
  payments,
  newHref,
}: {
  kind: "receipt" | "payment";
  status: PaymentStatus;
  total: string;
  paid: string;
  /** Taken off by approved credit or debit notes. */
  credited?: string;
  balance: string;
  payments: Settlement[];
  /** Where a new receipt or payment for it starts; null when the user cannot make one. */
  newHref: string | null;
}) {
  const { href } = useCompany();
  const word = kind === "receipt" ? "Received" : "Paid";
  return (
    <Card className="h-fit">
      <CardHeader title={kind === "receipt" ? "Receipts" : "Payments"} action={<PaymentStatusBadge status={status} />} />
      <CardBody className="space-y-3 text-sm">
        <dl className="space-y-1.5">
          <div className="flex justify-between">
            <dt className="text-muted-foreground">Total</dt>
            <dd className="tabular-nums">₹{formatAmount(total)}</dd>
          </div>
          <div className="flex justify-between">
            <dt className="text-muted-foreground">{word}</dt>
            <dd className="tabular-nums">₹{formatAmount(paid)}</dd>
          </div>
          {credited && Number(credited) > 0 && (
            <div className="flex justify-between">
              <dt className="text-muted-foreground">{kind === "receipt" ? "Credit notes" : "Debit notes"}</dt>
              <dd className="tabular-nums">₹{formatAmount(credited)}</dd>
            </div>
          )}
          <div className="flex justify-between border-t pt-2 font-semibold">
            <dt>Still owed</dt>
            <dd className="tabular-nums">₹{formatAmount(balance)}</dd>
          </div>
        </dl>
        {payments.length > 0 && (
          <ul className="space-y-1.5 border-t pt-3 text-[0.8125rem]">
            {payments.map((p) => (
              <li key={p.id} className="flex justify-between gap-2">
                <span>
                  <Link href={href(`finance/payments/${p.id}`)} className="font-medium hover:underline">
                    {p.number}
                  </Link>
                  <span className="text-muted-foreground"> · {formatDate(p.date)}</span>
                </span>
                <span className="tabular-nums">₹{formatAmount(p.amount)}</span>
              </li>
            ))}
          </ul>
        )}
        {newHref && (
          <Link href={newHref} className={buttonClass("outline", "sm", "w-full")}>
            <HandCoins />
            {kind === "receipt" ? "Record a receipt" : "Record a payment"}
          </Link>
        )}
      </CardBody>
    </Card>
  );
}
