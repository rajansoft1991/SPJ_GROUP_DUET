"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Ban, Download, Truck } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { STATES } from "@/lib/documents";
import {
  EWB_CANCEL_REASONS,
  TRANS_MODES,
  VEHICLE_REASONS,
  type EWayBillKind,
  type EWayBillRecord,
  type EWayBillView,
} from "@/lib/ewaybill";
import { formatAmount, useSales, useSalesCall } from "@/lib/sales";
import { formatDateTime } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { FormDialog, Select } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { fieldErrors, formError } from "@/components/admin/shared";

/**
 * The e-way bill of an approved invoice or stock transfer: whether one is needed, its number and
 * validity once made, and the vehicle it travels in. Shown when the company has e-way bills on and
 * the document moves goods, or when it already has one.
 */
export function EWayBillCard({ kind, docId }: { kind: EWayBillKind; docId: string }) {
  const view = useSales<EWayBillView>(`ewaybills/${kind}/${docId}`);
  const v = view.data;
  if (!v) return null;
  if (!v.applicable && !v.record) {
    if (!v.reason) return null;
    return (
      <Card className="h-fit">
        <CardHeader title="E-way bill" />
        <CardBody className="text-sm text-muted-foreground">{v.reason}</CardBody>
      </Card>
    );
  }
  return <Panel kind={kind} v={v} />;
}

const label = (kind: EWayBillKind) => (kind === "invoice" ? "invoice" : "transfer");

const Item = ({ k, children }: { k: string; children: React.ReactNode }) => (
  <div>
    <dt className="text-[0.75rem] uppercase tracking-wide text-muted-foreground">{k}</dt>
    <dd>{children}</dd>
  </div>
);

function Panel({ kind, v }: { kind: EWayBillKind; v: EWayBillView }) {
  const { call, refresh } = useSalesCall();
  const [open, setOpen] = useState<"" | "generate" | "vehicle" | "cancel">("");
  const rec = v.record;
  const standing = rec?.status === "generated";
  const sandbox = (rec?.mode ?? v.mode) === "sandbox";
  const canStillCancel = standing && !!v.cancelBy && new Date(v.cancelBy) > new Date();

  const download = () => {
    const blob = new Blob([JSON.stringify(v.payload, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = Object.assign(document.createElement("a"), { href: url, download: `${v.number.replaceAll("/", "-")}-ewaybill.json` });
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <Card className="h-fit">
      <CardHeader
        title="E-way bill"
        action={
          <span className="flex gap-1">
            {sandbox && <Badge tone="warning">Sandbox</Badge>}
            {standing && !v.expired && !v.partBPending && <Badge tone="success">Valid</Badge>}
            {standing && v.partBPending && <Badge tone="warning">Vehicle pending</Badge>}
            {standing && v.expired && <Badge tone="danger">Expired</Badge>}
            {rec?.status === "cancelled" && <Badge tone="danger">Cancelled</Badge>}
            {rec?.status === "failed" && <Badge tone="danger">Refused</Badge>}
            {!rec && <Badge tone={v.required ? "warning" : "neutral"}>{v.required ? "Needed" : "Optional"}</Badge>}
          </span>
        }
      />
      <CardBody className="space-y-3 text-sm">
        {sandbox && (
          <p className="text-[0.8125rem] text-muted-foreground">
            Sandbox mode answers here without the e-way bill portal, so this number is not valid for moving goods.
          </p>
        )}

        {standing && rec && (
          <dl className="space-y-2">
            <Item k="E-way bill no">
              <span className="font-mono text-base font-semibold tabular-nums">{rec.ewbNo}</span>
            </Item>
            <div className="flex flex-wrap gap-x-6 gap-y-2">
              <Item k="Made">{formatDateTime(rec.ewbAt)}</Item>
              <Item k="Valid until">{rec.validUpto ? formatDateTime(rec.validUpto) : "Starts with the vehicle"}</Item>
            </div>
            <div className="flex flex-wrap gap-x-6 gap-y-2">
              <Item k="By">
                {TRANS_MODES[rec.transMode] ?? rec.transMode}, {rec.distanceKm} km
              </Item>
              {rec.vehicleNo && (
                <Item k="Vehicle">
                  <span className="font-mono">{rec.vehicleNo}</span>
                </Item>
              )}
              {rec.transDocNo && (
                <Item k="Transport doc">
                  {rec.transDocNo}
                  {rec.transDocDate ? `, ${rec.transDocDate}` : ""}
                </Item>
              )}
            </div>
            {(rec.transporterName || rec.transporterId) && (
              <Item k="Transporter">
                {rec.transporterName} {rec.transporterId && <code className="text-[0.75rem] text-muted-foreground">{rec.transporterId}</code>}
              </Item>
            )}
            <p className="text-[0.8125rem] text-muted-foreground">Made by {rec.createdBy}.</p>
          </dl>
        )}

        {standing && v.partBPending && (
          <Alert title="No vehicle yet">
            The e-way bill is made, but it starts being valid only once the vehicle number is added. The goods can&apos;t move until then.
          </Alert>
        )}
        {standing && v.expired && (
          <Alert tone="error" title="Validity over">
            The portal lets the transporter extend it around the time it runs out. Otherwise make a new one after cancelling this.
          </Alert>
        )}
        {rec?.status === "cancelled" && (
          <Alert tone="error" title={`Cancelled ${formatDateTime(rec.cancelledAt)} by ${rec.cancelledBy ?? "someone"}`}>
            {EWB_CANCEL_REASONS[rec.cancelReason ?? ""] ?? "Cancelled"}: {rec.cancelRemark}
          </Alert>
        )}
        {rec?.status === "failed" && (
          <Alert tone="error" title="The portal refused it">
            {rec.error}
          </Alert>
        )}

        {!standing && (
          <p className="text-muted-foreground">
            {v.from.place} to {v.to.place || v.to.name}, goods worth ₹{formatAmount(v.value)}.{" "}
            {v.required
              ? `Above the ₹${formatAmount(v.threshold)} limit, so the goods need an e-way bill before they move.`
              : (v.reason ?? "")}
          </p>
        )}
        {!standing && v.applicable && v.problems.length > 0 && (
          <Alert tone="error" title="Fix these first">
            <ul className="list-disc space-y-0.5 pl-4">
              {v.problems.map((p, i) => (
                <li key={i}>{p.field ? `${p.field}: ${p.message}` : p.message}</li>
              ))}
            </ul>
          </Alert>
        )}
        {standing && v.cancelBy && (
          <p className="text-[0.8125rem] text-muted-foreground">
            {canStillCancel
              ? `The portal takes a cancellation until ${formatDateTime(v.cancelBy)}. While it stands, the ${label(kind)} itself can't be cancelled.`
              : `The 24-hour window to cancel closed on ${formatDateTime(v.cancelBy)}.`}
          </p>
        )}

        <div className="flex flex-wrap gap-2 pt-1">
          {v.can.generate && (
            <Button size="sm" onClick={() => setOpen("generate")}>
              <Truck />
              {rec?.status === "failed" ? "Try again" : "Make e-way bill"}
            </Button>
          )}
          {v.can.vehicle && (
            <Button size="sm" variant={v.partBPending ? "primary" : "outline"} onClick={() => setOpen("vehicle")}>
              <Truck />
              {v.partBPending ? "Add vehicle" : "Change vehicle"}
            </Button>
          )}
          {v.can.cancel && canStillCancel && (
            <Button size="sm" variant="outline" onClick={() => setOpen("cancel")}>
              <Ban />
              Cancel e-way bill
            </Button>
          )}
          {!!v.payload && (
            <Button size="sm" variant="ghost" onClick={download}>
              <Download />
              JSON
            </Button>
          )}
        </div>

        {rec && rec.vehicles.length > 0 && (
          <div className="border-t pt-3">
            <p className="mb-2 text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Vehicles</p>
            <ol className="space-y-1.5 text-[0.8125rem]">
              {rec.vehicles.map((e, i) => (
                <li key={i}>
                  <span className="font-mono">{e.vehicleNo || e.transDocNo || TRANS_MODES[e.transMode]}</span>
                  <span className="text-muted-foreground">
                    {" "}
                    from {e.fromPlace} · {e.reason ? VEHICLE_REASONS[e.reason] : "with the e-way bill"}
                    {e.remark && e.reason ? `: ${e.remark}` : ""} · {formatDateTime(e.at)} · {e.by}
                  </span>
                </li>
              ))}
            </ol>
          </div>
        )}
        {v.history.length > 0 && <Earlier history={v.history} />}
      </CardBody>

      {open === "generate" && <GenerateDialog kind={kind} v={v} call={call} refresh={refresh} onClose={() => setOpen("")} />}
      {open === "vehicle" && rec && <VehicleDialog kind={kind} v={v} rec={rec} call={call} refresh={refresh} onClose={() => setOpen("")} />}
      {open === "cancel" && rec && <CancelDialog kind={kind} v={v} rec={rec} call={call} refresh={refresh} onClose={() => setOpen("")} />}
    </Card>
  );
}

function Earlier({ history }: { history: EWayBillRecord[] }) {
  return (
    <div className="border-t pt-3">
      <p className="mb-2 text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Earlier e-way bills</p>
      <ul className="space-y-1 text-[0.8125rem] text-muted-foreground">
        {history.map((h) => (
          <li key={h.id}>
            <span className="font-mono text-foreground">{h.ewbNo ?? "Refused"}</span> · {h.status === "cancelled" ? "cancelled" : h.status} ·{" "}
            {formatDateTime(h.cancelledAt ?? h.createdAt)}
          </li>
        ))}
      </ul>
    </div>
  );
}

type Call = ReturnType<typeof useSalesCall>["call"];
type DialogProps = { kind: EWayBillKind; v: EWayBillView; call: Call; refresh: () => void; onClose: () => void };

function GenerateDialog({ kind, v, call, refresh, onClose }: DialogProps) {
  const sandbox = v.mode === "sandbox";
  const [f, setF] = useState({
    transMode: "1",
    distanceKm: "",
    vehicleNo: "",
    vehicleType: "R",
    transporterId: "",
    transporterName: "",
    transDocNo: "",
    transDocDate: "",
  });
  const [ship, setShip] = useState(v.export);
  const [to, setTo] = useState({ line1: "", line2: "", city: "", postalCode: "", stateCode: "" });
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setF({ ...f, [k]: e.target.value });
  const road = f.transMode === "1";

  const save = useMutation({
    mutationFn: () =>
      call<EWayBillView>(`ewaybills/${kind}/${v.docId}/generate`, "POST", {
        ...f,
        distanceKm: Number(f.distanceKm) || 0,
        vehicleNo: road ? f.vehicleNo : "",
        transDocDate: f.transDocDate || null,
        shipTo: ship ? to : null,
      }),
    onSuccess: () => {
      toast.success(sandbox ? "Sandbox e-way bill made. It is for testing only." : "E-way bill made. Its number is on the print.");
      refresh();
      onClose();
    },
    onError: (e) => {
      if (Object.keys(fieldErrors(e)).length === 0) toast.error(errorMessage(e));
      refresh();
    },
  });
  const err = fieldErrors(save.error);
  const shown = ["transMode", "distanceKm", "vehicleNo", "vehicleType", "transporterId", "transporterName", "transDocNo", "transDocDate",
    "shipTo.line1", "shipTo.city", "shipTo.postalCode", "shipTo.stateCode"];
  const general = formError(save.error, shown);

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={sandbox ? `Make a sandbox e-way bill for ${v.number}?` : `Make the e-way bill for ${v.number}?`}
      description={`${v.from.place} to ${v.to.place || v.to.name}, goods worth ₹${formatAmount(v.value)}. Part B (the vehicle) can be given now, or by road left to the transporter.`}
      className="max-w-lg"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Not now
          </Button>
          <Button loading={save.isPending} onClick={() => save.mutate()}>
            {sandbox ? "Make sandbox e-way bill" : "Make e-way bill"}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        {general && <Alert tone="error">{general}</Alert>}
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Mode" htmlFor="ewb-mode" error={err.transMode}>
            <Select id="ewb-mode" value={f.transMode} onChange={set("transMode")}>
              {Object.entries(TRANS_MODES).map(([c, t]) => (
                <option key={c} value={c}>
                  {t}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="Distance (km)" htmlFor="ewb-km" error={err.distanceKm} hint="From the dispatch PIN code to the delivery PIN code.">
            <Input id="ewb-km" inputMode="numeric" value={f.distanceKm} onChange={set("distanceKm")} />
          </Field>
        </div>
        {road ? (
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Vehicle number" htmlFor="ewb-veh" error={err.vehicleNo} hint="Leave empty if the transporter adds it.">
              <Input id="ewb-veh" placeholder="MH04AB1234" value={f.vehicleNo} onChange={set("vehicleNo")} />
            </Field>
            <Field label="Vehicle type" htmlFor="ewb-vt" error={err.vehicleType}>
              <Select id="ewb-vt" value={f.vehicleType} onChange={set("vehicleType")}>
                <option value="R">Regular</option>
                <option value="O">Over-dimensional cargo</option>
              </Select>
            </Field>
          </div>
        ) : null}
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={road ? "LR / transport doc no" : "RR / airway bill / B/L no"} htmlFor="ewb-tdn" error={err.transDocNo}>
            <Input id="ewb-tdn" maxLength={15} value={f.transDocNo} onChange={set("transDocNo")} />
          </Field>
          <Field label="Its date" htmlFor="ewb-tdd" error={err.transDocDate}>
            <Input id="ewb-tdd" type="date" min={v.date} value={f.transDocDate} onChange={set("transDocDate")} />
          </Field>
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Transporter GSTIN / id" htmlFor="ewb-tid" error={err.transporterId} hint={road ? "Needed if the vehicle is added later." : undefined}>
            <Input id="ewb-tid" maxLength={15} value={f.transporterId} onChange={set("transporterId")} />
          </Field>
          <Field label="Transporter name" htmlFor="ewb-tnm" error={err.transporterName}>
            <Input id="ewb-tnm" value={f.transporterName} onChange={set("transporterName")} />
          </Field>
        </div>
        <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" checked={ship} disabled={v.export} onChange={(e) => setShip(e.target.checked)} />
          {v.export ? "Export: give the port or place in India the goods go to" : "The goods go to another address than the customer's"}
        </label>
        {ship && (
          <div className="grid gap-4 rounded-md border p-3 sm:grid-cols-2">
            <div className="sm:col-span-2">
              <Field label="Address" htmlFor="ewb-l1" error={err["shipTo.line1"]}>
                <Input id="ewb-l1" value={to.line1} onChange={(e) => setTo({ ...to, line1: e.target.value })} />
              </Field>
            </div>
            <Field label="City" htmlFor="ewb-city" error={err["shipTo.city"]}>
              <Input id="ewb-city" value={to.city} onChange={(e) => setTo({ ...to, city: e.target.value })} />
            </Field>
            <Field label="PIN code" htmlFor="ewb-pin" error={err["shipTo.postalCode"]}>
              <Input id="ewb-pin" inputMode="numeric" maxLength={6} value={to.postalCode} onChange={(e) => setTo({ ...to, postalCode: e.target.value })} />
            </Field>
            <div className="sm:col-span-2">
              <Field label="State" htmlFor="ewb-st" error={err["shipTo.stateCode"]}>
                <Select id="ewb-st" value={to.stateCode} onChange={(e) => setTo({ ...to, stateCode: e.target.value })}>
                  <option value="">Choose the state</option>
                  {STATES.filter((s) => s.code !== "96").map((s) => (
                    <option key={s.code} value={s.code}>
                      {s.name}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
          </div>
        )}
        {sandbox && <p className="text-[0.8125rem] text-muted-foreground">Sandbox mode is for testing: nothing reaches the e-way bill portal.</p>}
      </div>
    </FormDialog>
  );
}

function VehicleDialog({ kind, v, rec, call, refresh, onClose }: DialogProps & { rec: EWayBillRecord }) {
  const first = v.partBPending;
  const [f, setF] = useState({
    transMode: rec.transMode || "1",
    vehicleNo: "",
    vehicleType: rec.vehicleType ?? "R",
    transDocNo: "",
    transDocDate: "",
    fromPlace: first ? v.fromPlace : "",
    reason: first ? "4" : "",
    remark: "",
  });
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setF({ ...f, [k]: e.target.value });
  const road = f.transMode === "1";
  const save = useMutation({
    mutationFn: () =>
      call<EWayBillView>(`ewaybills/${kind}/${v.docId}/vehicle`, "POST", {
        ...f,
        vehicleNo: road ? f.vehicleNo : "",
        transDocDate: f.transDocDate || null,
      }),
    onSuccess: () => {
      toast.success(first ? "Vehicle added. The e-way bill is valid from now." : "Vehicle changed on the e-way bill.");
      refresh();
      onClose();
    },
    onError: (e) => {
      if (Object.keys(fieldErrors(e)).length === 0) toast.error(errorMessage(e));
    },
  });
  const err = fieldErrors(save.error);
  const general = formError(save.error, ["transMode", "vehicleNo", "vehicleType", "transDocNo", "transDocDate", "fromPlace", "reason", "remark"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={first ? `Add the vehicle for e-way bill ${rec.ewbNo}` : `Change the vehicle on e-way bill ${rec.ewbNo}`}
      description={first ? "The validity starts when the vehicle is given." : "The validity stays as it is."}
      className="max-w-lg"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Not now
          </Button>
          <Button loading={save.isPending} onClick={() => save.mutate()}>
            {first ? "Add vehicle" : "Change vehicle"}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        {general && <Alert tone="error">{general}</Alert>}
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Mode" htmlFor="ewv-mode" error={err.transMode}>
            <Select id="ewv-mode" value={f.transMode} onChange={set("transMode")}>
              {Object.entries(TRANS_MODES).map(([c, t]) => (
                <option key={c} value={c}>
                  {t}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="Goods are now at" htmlFor="ewv-from" error={err.fromPlace}>
            <Input id="ewv-from" value={f.fromPlace} onChange={set("fromPlace")} />
          </Field>
        </div>
        {road ? (
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Vehicle number" htmlFor="ewv-veh" error={err.vehicleNo}>
              <Input id="ewv-veh" placeholder="MH04AB1234" value={f.vehicleNo} onChange={set("vehicleNo")} />
            </Field>
            <Field label="Vehicle type" htmlFor="ewv-vt" error={err.vehicleType}>
              <Select id="ewv-vt" value={f.vehicleType} onChange={set("vehicleType")}>
                <option value="R">Regular</option>
                <option value="O">Over-dimensional cargo</option>
              </Select>
            </Field>
          </div>
        ) : (
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="RR / airway bill / B/L no" htmlFor="ewv-tdn" error={err.transDocNo}>
              <Input id="ewv-tdn" maxLength={15} value={f.transDocNo} onChange={set("transDocNo")} />
            </Field>
            <Field label="Its date" htmlFor="ewv-tdd" error={err.transDocDate}>
              <Input id="ewv-tdd" type="date" min={v.date} value={f.transDocDate} onChange={set("transDocDate")} />
            </Field>
          </div>
        )}
        {!first && (
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Reason" htmlFor="ewv-reason" error={err.reason}>
              <Select id="ewv-reason" value={f.reason} onChange={set("reason")}>
                <option value="">Choose a reason</option>
                {Object.entries(VEHICLE_REASONS)
                  .filter(([c]) => c !== "4")
                  .map(([c, t]) => (
                    <option key={c} value={c}>
                      {t}
                    </option>
                  ))}
              </Select>
            </Field>
            <Field label="Remark" htmlFor="ewv-remark" error={err.remark} hint={f.reason === "3" ? "Needed for Other." : undefined}>
              <Input id="ewv-remark" maxLength={50} value={f.remark} onChange={set("remark")} />
            </Field>
          </div>
        )}
      </div>
    </FormDialog>
  );
}

function CancelDialog({ kind, v, rec, call, refresh, onClose }: DialogProps & { rec: EWayBillRecord }) {
  const [reason, setReason] = useState("");
  const [remark, setRemark] = useState("");
  const save = useMutation({
    mutationFn: () => call<EWayBillView>(`ewaybills/${kind}/${v.docId}/cancel`, "POST", { reason, remark: remark.trim() }),
    onSuccess: () => {
      toast.success(`E-way bill cancelled. You can make a new one, or cancel the ${label(kind)} itself if you need to.`);
      refresh();
      onClose();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const remarkOk = remark.trim().length >= 3 && remark.trim().length <= 50;
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Cancel e-way bill ${rec.ewbNo}?`}
      description="Do this only if the goods have not moved. Once cancelled, the number can't be used again."
      className="max-w-md"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Keep it
          </Button>
          <Button variant="destructive" loading={save.isPending} disabled={!reason || !remarkOk} onClick={() => save.mutate()}>
            Cancel e-way bill
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <Field label="Reason" htmlFor="ewc-reason">
          <Select id="ewc-reason" value={reason} onChange={(e) => setReason(e.target.value)}>
            <option value="">Choose a reason</option>
            {Object.entries(EWB_CANCEL_REASONS).map(([c, t]) => (
              <option key={c} value={c}>
                {t}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Remark" htmlFor="ewc-remark" hint="3 to 50 characters, sent to the portal.">
          <Input id="ewc-remark" maxLength={50} value={remark} onChange={(e) => setRemark(e.target.value)} />
        </Field>
      </div>
    </FormDialog>
  );
}
