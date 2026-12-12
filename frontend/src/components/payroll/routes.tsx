"use client";

import { useParams } from "next/navigation";
import { PayslipView } from "./payslip-print";
import { RunDetailView } from "./run-detail";

// Ids come from the address; keyed on them so moving between runs or payslips starts fresh.

export function RunDetailRoute() {
  const { runId } = useParams<{ runId: string }>();
  return <RunDetailView key={runId} runId={runId} />;
}

export function PayslipRoute() {
  const { runId, employeeId } = useParams<{ runId: string; employeeId: string }>();
  return <PayslipView key={`${runId}/${employeeId}`} runId={runId} employeeId={employeeId} />;
}
