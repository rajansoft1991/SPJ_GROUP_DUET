// E-way bills: the permit the E-Way Bill portal gives for moving goods worth more than the limit,
// for a sales invoice or a stock transfer between branches. The server builds the portal's JSON,
// checks it, reports it and keeps the number, validity and vehicle changes it gets back.

export type EWayBillMode = "sandbox" | "live";
export type EWayBillKind = "invoice" | "transfer";
export type EWayBillStatus = "generated" | "failed" | "cancelled";
export type EWayBillDocType = "sales.invoice" | "inventory.stock_transfer";

export interface EWayBillSettings {
  enabled: boolean;
  threshold: string;
  mode: EWayBillMode;
  provider: string;
  apiUrl: string;
  clientId: string;
  username: string;
}

export interface EWayBillVehicle {
  vehicleNo: string;
  transMode: string;
  transDocNo?: string;
  fromPlace: string;
  reason: string;
  remark?: string;
  at: string;
  by: string;
}

export interface EWayBillRecord {
  id: string;
  status: EWayBillStatus;
  mode: EWayBillMode;
  ewbNo: string | null;
  ewbAt: string | null;
  validUpto: string | null;
  distanceKm: number;
  transMode: string;
  vehicleNo: string | null;
  vehicleType: string | null;
  transporterId: string | null;
  transporterName: string | null;
  transDocNo: string | null;
  transDocDate: string | null;
  vehicles: EWayBillVehicle[];
  error: string | null;
  cancelReason: string | null;
  cancelRemark: string | null;
  cancelledAt: string | null;
  cancelledBy: string | null;
  createdBy: string;
  createdAt: string;
}

export interface EWayBillEnd {
  name: string;
  gstin: string;
  place: string;
  pin: string;
  state: string;
}

export interface EWayBillView {
  docType: EWayBillDocType;
  docId: string;
  number: string;
  date: string;
  docStatus: string;
  from: EWayBillEnd;
  to: EWayBillEnd;
  value: string;
  threshold: string;
  applicable: boolean;
  required: boolean;
  reason?: string;
  problems: { field: string; message: string }[];
  export: boolean;
  record: EWayBillRecord | null;
  payload: unknown;
  history: EWayBillRecord[];
  mode: EWayBillMode;
  cancelBy: string | null;
  expired: boolean;
  partBPending: boolean;
  fromPlace: string;
  can: { generate: boolean; vehicle: boolean; cancel: boolean };
}

/** What a print carries once the document has an e-way bill. */
export interface EWayBillPrint {
  ewbNo: string;
  ewbAt: string;
  validUpto: string | null;
  vehicleNo: string | null;
  sandbox: boolean;
}

export type EWayBillListStatus = "" | "pending" | EWayBillStatus;

export interface EWayBillRow {
  docType: EWayBillDocType;
  docId: string;
  number: string;
  date: string;
  branch: string;
  party: string;
  value: string;
  required: boolean;
  status: "pending" | EWayBillStatus;
  ewbNo: string | null;
  ewbAt: string | null;
  validUpto: string | null;
  vehicleNo: string | null;
  mode: EWayBillMode | null;
  error: string | null;
}

export interface EWayBillsResponse {
  settings: { enabled: boolean; mode: EWayBillMode; threshold: string };
  items: EWayBillRow[];
  counts: Record<string, number>;
  page: number;
  pageSize: number;
  total: number;
}

export const TRANS_MODES: Record<string, string> = {
  "1": "Road",
  "2": "Rail",
  "3": "Air",
  "4": "Ship",
};

/** Why Part B changes on the way. 4, the first vehicle, is set by the server. */
export const VEHICLE_REASONS: Record<string, string> = {
  "1": "Breakdown",
  "2": "Transhipment",
  "3": "Other",
  "4": "First vehicle",
};

/** The portal's cancellation reasons, by its codes. */
export const EWB_CANCEL_REASONS: Record<string, string> = {
  "1": "Duplicate",
  "2": "Order cancelled",
  "3": "Data entry mistake",
  "4": "Other",
};

export const EWB_MODE_LABEL: Record<EWayBillMode, string> = {
  sandbox: "Sandbox (test)",
  live: "Live (e-way bill portal)",
};

export const ewbKindOf = (docType: EWayBillDocType): EWayBillKind =>
  docType === "sales.invoice" ? "invoice" : "transfer";

/** Whether a standing e-way bill's validity is over. */
export const ewbExpired = (validUpto: string | null) =>
  !!validUpto && new Date(validUpto) < new Date();
