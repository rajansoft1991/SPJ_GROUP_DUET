"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { downloadFile } from "@/lib/documents";
import { useMasters, useMastersCall } from "@/lib/masters";
import type { RefEntry } from "@/lib/refcat";
import { Button } from "@/components/ui/button";
import { FormDialog, Select } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { Loaded, Segmented, fieldErrors } from "@/components/admin/shared";
import { useMasterScope } from "./scope";

/*
 * Duet D2.3: a group Party's addresses (group geography from state to village, police station and
 * post office), contact people, identity extras and private documents. Changing them changes the
 * Party for every company of the group and needs the right to edit parties at the group. A saved
 * document keeps the address it printed.
 */

type Ref = { id: string; code: string; name: string; active: boolean };
type Address = {
  id: string; purpose: string; label: string | null; line1: string; line2: string | null; line3: string | null; area: string;
  place: Ref | null; state: Ref | null; district: Ref | null; subDistrict: Ref | null; block: Ref | null; policeStation: Ref | null; postOffice: Ref | null;
  pin: string | null; validFrom: string; validTo: string | null; version: number;
};
type Contact = {
  id: string; purpose: string; name: string; designation: string | null; mobile1: string; mobile2: string | null; mobile3: string | null; mobile4: string | null;
  whatsapp: string | null; landline: string | null; countryCode: string; email: string | null; version: number;
};
type Attachment = { id: string; kind: string; title: string; reference: string | null; mime: string; size: number; createdAt: string; createdBy: string | null };
type Details = {
  identity: { website: string | null; tan: string | null; panCheck: string; panCheckSource: string | null; panCheckDate: string | null };
  addresses: Address[]; contacts: Contact[]; attachments: Attachment[]; can: { edit: boolean; download: boolean };
};
type Party = { id: string; code: string; legalName: string; version: number };

const PURPOSES = ["billing", "delivery", "office", "registered", "other"];
const KINDS: [string, string][] = [["photo", "Photo"], ["pan_card", "PAN card"], ["gst_certificate", "GST certificate"], ["cancelled_cheque", "Cancelled cheque"], ["trade_licence", "Trade licence"], ["agreement", "Agreement"], ["other", "Other"]];

export function PartyDetailsDialog({ party, onClose }: { party: Party; onClose: () => void }) {
  const q = useMasters<Details>(`parties/${party.id}/details`);
  const [tab, setTab] = useState<"addresses" | "contacts" | "identity" | "documents">("addresses");
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={`${party.code} · ${party.legalName}`} className="max-w-3xl"
      footer={<Button variant="ghost" onClick={onClose}>Close</Button>}>
      <Segmented label="Party details" value={tab} onChange={setTab}
        options={[{ value: "addresses", label: "Addresses" }, { value: "contacts", label: "Contacts" }, { value: "identity", label: "Identity" }, { value: "documents", label: "Documents" }]} />
      <div className="mt-4">
        <Loaded query={q}>
          {(d) => (
            <>
              {!d.can.edit && <p className="mb-3 text-[0.8125rem] text-muted-foreground">View only. Changing a party needs the right to edit parties given at the group.</p>}
              {tab === "addresses" && <Addresses party={party} list={d.addresses} edit={d.can.edit} />}
              {tab === "contacts" && <Contacts party={party} list={d.contacts} edit={d.can.edit} />}
              {tab === "identity" && <Identity party={party} id={d.identity} edit={d.can.edit} />}
              {tab === "documents" && <Documents party={party} list={d.attachments} edit={d.can.edit} download={d.can.download} />}
            </>
          )}
        </Loaded>
      </div>
    </FormDialog>
  );
}

const placeLine = (a: Address) =>
  [a.place?.name, a.block?.name, a.subDistrict?.name, a.district?.name, a.state?.name].filter(Boolean).join(", ") +
  (a.policeStation ? ` · थाना ${a.policeStation.name}` : "") + (a.postOffice ? ` · PO ${a.postOffice.name}` : "") + (a.pin ? ` · PIN ${a.pin}` : "");

function useChildren(key: string, parent: string | null) {
  const p = new URLSearchParams({ status: "active", pageSize: "100" });
  if (parent) p.set("parent", parent);
  return useMasters<{ entries: RefEntry[] }>(`ref/${key}?${p}`, key === "states" || !!parent);
}

function Addresses({ party, list, edit }: { party: Party; list: Address[]; edit: boolean }) {
  const [open, setOpen] = useState<Address | "new" | null>(null);
  return (
    <div className="space-y-3">
      {list.length === 0 && <p className="text-sm text-muted-foreground">No address yet.</p>}
      {list.map((a) => (
        <Card key={a.id} className="p-3 text-sm" data-address={a.purpose}>
          <div className="flex items-start justify-between gap-2">
            <div>
              <Badge tone="neutral">{a.purpose}</Badge> {a.label}
              <div className="mt-1">{[a.line1, a.line2, a.line3].filter(Boolean).join(", ")}</div>
              <div className="text-[0.8125rem] text-muted-foreground">{placeLine(a)} · {a.area}</div>
            </div>
            {edit && <Button variant="ghost" size="sm" onClick={() => setOpen(a)}>Edit</Button>}
          </div>
        </Card>
      ))}
      {edit && <Button onClick={() => setOpen("new")}>Add address</Button>}
      {open && <AddressForm party={party} address={open === "new" ? null : open} onClose={() => setOpen(null)} />}
    </div>
  );
}

function AddressForm({ party, address, onClose }: { party: Party; address: Address | null; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const [f, setF] = useState({
    purpose: address?.purpose ?? "billing", label: address?.label ?? "", line1: address?.line1 ?? "", line2: address?.line2 ?? "", line3: address?.line3 ?? "",
    area: address?.area ?? "urban", stateId: address?.state?.id ?? "", districtId: address?.district?.id ?? "", subDistrictId: address?.subDistrict?.id ?? "",
    blockId: address?.block?.id ?? "", placeId: address?.place?.id ?? "", policeStationId: address?.policeStation?.id ?? "", postOfficeId: address?.postOffice?.id ?? "",
    pin: address?.pin ?? "",
  });
  const states = useChildren("states", null);
  const districts = useChildren("districts", f.stateId || null);
  const subs = useChildren("sub-districts", f.districtId || null);
  const blocks = useChildren("blocks", f.districtId || null);
  const villages = useChildren("villages", f.blockId || null);
  const towns = useChildren("towns", f.districtId || null);
  const police = useChildren("police-stations", f.districtId || null);
  const posts = useChildren("post-offices", f.districtId || null);
  const save = useMutation({
    mutationFn: () => {
      const body = Object.fromEntries(Object.entries(f).map(([k, v]) => [k, v === "" ? null : v]));
      return address
        ? call(`parties/${party.id}/addresses/${address.id}`, "PUT", { ...body, version: address.version })
        : call(`parties/${party.id}/addresses`, "POST", body);
    },
    onSuccess: () => { refresh(); onClose(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  const set = (k: keyof typeof f, v: string, clear: (keyof typeof f)[] = []) => setF({ ...f, [k]: v, ...Object.fromEntries(clear.map((c) => [c, ""])) });
  const pick = (id: string, label: string, k: keyof typeof f, q: { data?: { entries: RefEntry[] } }, clear: (keyof typeof f)[] = []) => (
    <Field label={label} htmlFor={id} error={fe[k]}>
      <Select id={id} value={f[k]} onChange={(e) => set(k, e.target.value, clear)}>
        <option value="">—</option>
        {q.data?.entries.map((x) => <option key={x.id} value={x.id}>{x.name}{x.ref ? ` (${x.ref})` : ""}</option>)}
      </Select>
    </Field>
  );
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={address ? "Edit address" : "Add address"} className="max-w-2xl"
      footer={<><Button variant="ghost" onClick={onClose}>Close</Button><Button loading={save.isPending} onClick={() => save.mutate()}>Save</Button></>}>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label="Purpose" htmlFor="ad-purpose" error={fe.purpose}>
          <Select id="ad-purpose" value={f.purpose} onChange={(e) => set("purpose", e.target.value)}>
            {PURPOSES.map((p) => <option key={p} value={p}>{p}</option>)}
          </Select>
        </Field>
        <Field label="Area" htmlFor="ad-area">
          <Select id="ad-area" value={f.area} onChange={(e) => set("area", e.target.value)}>
            <option value="urban">Urban</option>
            <option value="rural">Rural</option>
          </Select>
        </Field>
        <Field label="Address 1" htmlFor="ad-1" error={fe.line1}><Input id="ad-1" value={f.line1} maxLength={120} onChange={(e) => set("line1", e.target.value)} /></Field>
        <Field label="Address 2" htmlFor="ad-2" error={fe.line2}><Input id="ad-2" value={f.line2} maxLength={120} onChange={(e) => set("line2", e.target.value)} /></Field>
        <Field label="Address 3" htmlFor="ad-3" error={fe.line3}><Input id="ad-3" value={f.line3} maxLength={120} onChange={(e) => set("line3", e.target.value)} /></Field>
        {pick("ad-state", "State", "stateId", states, ["districtId", "subDistrictId", "blockId", "placeId", "policeStationId", "postOfficeId"])}
        {pick("ad-district", "District", "districtId", districts, ["subDistrictId", "blockId", "placeId", "policeStationId", "postOfficeId"])}
        {pick("ad-sub", "Sub-district", "subDistrictId", subs)}
        {f.area === "rural" ? pick("ad-block", "Block", "blockId", blocks, ["placeId"]) : null}
        {pick("ad-place", f.area === "rural" ? "Village or panchayat" : "Town", "placeId", f.area === "rural" ? villages : towns)}
        {pick("ad-ps", "Police station (थाना)", "policeStationId", police)}
        {pick("ad-po", "Post office", "postOfficeId", posts)}
        <Field label="PIN" htmlFor="ad-pin" error={fe.pin}><Input id="ad-pin" inputMode="numeric" maxLength={6} value={f.pin} onChange={(e) => set("pin", e.target.value)} /></Field>
      </div>
    </FormDialog>
  );
}

function Contacts({ party, list, edit }: { party: Party; list: Contact[]; edit: boolean }) {
  const [open, setOpen] = useState<Contact | "new" | null>(null);
  return (
    <div className="space-y-3">
      {list.length === 0 && <p className="text-sm text-muted-foreground">No contact yet.</p>}
      {list.map((c) => (
        <Card key={c.id} className="flex items-start justify-between gap-2 p-3 text-sm">
          <div>
            <span className="font-medium">{c.name}</span>{c.designation ? ` · ${c.designation}` : ""} <Badge tone="neutral">{c.purpose}</Badge>
            <div className="text-[0.8125rem] text-muted-foreground">
              Mobile +{c.countryCode} {c.mobile1}{c.whatsapp ? ` · WhatsApp ${c.whatsapp}` : ""}{c.email ? ` · ${c.email}` : ""}
            </div>
          </div>
          {edit && <Button variant="ghost" size="sm" onClick={() => setOpen(c)}>Edit</Button>}
        </Card>
      ))}
      {edit && <Button onClick={() => setOpen("new")}>Add contact</Button>}
      {open && <ContactForm party={party} contact={open === "new" ? null : open} onClose={() => setOpen(null)} />}
    </div>
  );
}

function ContactForm({ party, contact, onClose }: { party: Party; contact: Contact | null; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const [more, setMore] = useState(false);
  const [f, setF] = useState({
    purpose: contact?.purpose ?? "main", name: contact?.name ?? "", designation: contact?.designation ?? "", countryCode: contact?.countryCode ?? "91",
    mobile1: contact?.mobile1 ?? "", whatsapp: contact?.whatsapp ?? "", landline: contact?.landline ?? "",
    mobile2: contact?.mobile2 ?? "", mobile3: contact?.mobile3 ?? "", mobile4: contact?.mobile4 ?? "", email: contact?.email ?? "",
  });
  const save = useMutation({
    mutationFn: () => {
      // Hidden fields are not sent, so the server keeps what they hold.
      const body: Record<string, unknown> = { purpose: f.purpose, name: f.name, designation: f.designation, countryCode: f.countryCode, mobile1: f.mobile1, whatsapp: f.whatsapp, landline: f.landline };
      if (more) Object.assign(body, { mobile2: f.mobile2, mobile3: f.mobile3, mobile4: f.mobile4, email: f.email });
      return contact ? call(`parties/${party.id}/contacts/${contact.id}`, "PUT", { ...body, version: contact.version }) : call(`parties/${party.id}/contacts`, "POST", body);
    },
    onSuccess: () => { refresh(); onClose(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  const input = (k: keyof typeof f, label: string, hint?: string) => (
    <Field label={label} htmlFor={`ct-${k}`} error={fe[k]} hint={hint}>
      <Input id={`ct-${k}`} value={f[k]} onChange={(e) => setF({ ...f, [k]: e.target.value })} />
    </Field>
  );
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={contact ? "Edit contact" : "Add contact"}
      footer={<><Button variant="ghost" onClick={onClose}>Close</Button><Button loading={save.isPending} onClick={() => save.mutate()}>Save</Button></>}>
      <div className="grid gap-3 sm:grid-cols-2">
        {input("name", "Main contact name")}
        {input("designation", "Designation")}
        {input("countryCode", "Country code", "91 for India. Another country or a landline says its code.")}
        {input("mobile1", "Mobile 1", "India: 10 digits starting 6 to 9.")}
        {input("whatsapp", "WhatsApp")}
        {input("landline", "Landline")}
        <label className="flex items-center gap-2 text-sm sm:col-span-2">
          <input type="checkbox" checked={more} onChange={(e) => setMore(e.target.checked)} /> Show Mobile 2 to 4 and email
        </label>
        {more && (<>{input("mobile2", "Mobile 2")}{input("mobile3", "Mobile 3")}{input("mobile4", "Mobile 4")}{input("email", "Email")}</>)}
      </div>
    </FormDialog>
  );
}

function Identity({ party, id, edit }: { party: Party; id: Details["identity"]; edit: boolean }) {
  const { call, refresh } = useMastersCall();
  const [f, setF] = useState({ website: id.website ?? "", tan: id.tan ?? "", panCheck: id.panCheck, panCheckSource: id.panCheckSource ?? "", panCheckDate: id.panCheckDate?.slice(0, 10) ?? "" });
  const save = useMutation({
    mutationFn: () => call(`parties/${party.id}/identity`, "PUT", { version: party.version, ...f, panCheckSource: f.panCheckSource || null, panCheckDate: f.panCheckDate || null }),
    onSuccess: () => { toast.success("Saved."); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <Field label="Website" htmlFor="id-web" error={fe.website}><Input id="id-web" disabled={!edit} value={f.website} onChange={(e) => setF({ ...f, website: e.target.value })} /></Field>
      <Field label="TAN" htmlFor="id-tan" error={fe.tan}><Input id="id-tan" disabled={!edit} className="uppercase" value={f.tan} onChange={(e) => setF({ ...f, tan: e.target.value })} /></Field>
      <Field label="PAN check" htmlFor="id-check" error={fe.panCheck} hint="The format check is automatic. Record an outside check only with its source and date.">
        <Select id="id-check" disabled={!edit} value={f.panCheck} onChange={(e) => setF({ ...f, panCheck: e.target.value })}>
          <option value="not_checked">Not checked</option>
          <option value="verified">Verified</option>
          <option value="failed">Failed</option>
        </Select>
      </Field>
      {f.panCheck !== "not_checked" && (
        <>
          <Field label="Checked at" htmlFor="id-src" error={fe.panCheckSource}><Input id="id-src" disabled={!edit} value={f.panCheckSource} onChange={(e) => setF({ ...f, panCheckSource: e.target.value })} /></Field>
          <Field label="Date of check" htmlFor="id-date" error={fe.panCheckDate}><Input id="id-date" type="date" disabled={!edit} value={f.panCheckDate} onChange={(e) => setF({ ...f, panCheckDate: e.target.value })} /></Field>
        </>
      )}
      {edit && <div className="sm:col-span-2"><Button loading={save.isPending} onClick={() => save.mutate()}>Save identity</Button></div>}
    </div>
  );
}

function Documents({ party, list, edit, download }: { party: Party; list: Attachment[]; edit: boolean; download: boolean }) {
  const { call, refresh } = useMastersCall();
  const { base } = useMasterScope();
  const [kind, setKind] = useState("photo");
  const [title, setTitle] = useState("");
  const [reference, setReference] = useState("");
  const [problem, setProblem] = useState<string | null>(null);
  const upload = useMutation({
    mutationFn: async (file: File) => {
      if (file.size > 100 * 1024) throw new Error("A file can be at most 100 KB.");
      const bytes = new Uint8Array(await file.arrayBuffer());
      let bin = "";
      bytes.forEach((b) => (bin += String.fromCharCode(b)));
      return call(`parties/${party.id}/attachments`, "POST", { kind, title: title || file.name, reference: reference || null, content: btoa(bin) });
    },
    onSuccess: () => { setTitle(""); setReference(""); setProblem(null); refresh(); },
    onError: (e) => setProblem(errorMessage(e)),
  });
  const open = (a: Attachment) =>
    downloadFile(`${base}/parties/${party.id}/attachments/${a.id}`, null).catch((e) => toast.error(errorMessage(e)));
  return (
    <div className="space-y-3">
      {list.length === 0 && <p className="text-sm text-muted-foreground">No document yet.</p>}
      {list.map((a) => (
        <Card key={a.id} className="flex items-center justify-between gap-2 p-3 text-sm">
          <div>
            <span className="font-medium">{a.title}</span> <Badge tone="neutral">{KINDS.find((k) => k[0] === a.kind)?.[1] ?? a.kind}</Badge>
            <div className="text-[0.8125rem] text-muted-foreground">{a.reference ?? ""} · {Math.ceil(a.size / 1024)} KB</div>
          </div>
          {download && <Button variant="ghost" size="sm" onClick={() => open(a)}>Download</Button>}
        </Card>
      ))}
      {edit && (
        <Card className="grid gap-3 p-3 sm:grid-cols-2">
          {problem && <Alert tone="error" className="sm:col-span-2">{problem}</Alert>}
          <Field label="Kind" htmlFor="doc-kind">
            <Select id="doc-kind" value={kind} onChange={(e) => setKind(e.target.value)}>{KINDS.map(([v, l]) => <option key={v} value={v}>{l}</option>)}</Select>
          </Field>
          <Field label="Title" htmlFor="doc-title"><Input id="doc-title" value={title} onChange={(e) => setTitle(e.target.value)} /></Field>
          <Field label="Document number" htmlFor="doc-ref" hint="Shown masked. Aadhaar is not collected."><Input id="doc-ref" value={reference} onChange={(e) => setReference(e.target.value)} /></Field>
          <Field label="File (JPEG, PNG, WebP or PDF, at most 100 KB)" htmlFor="doc-file">
            <Input id="doc-file" type="file" accept="image/jpeg,image/png,image/webp,application/pdf" onChange={(e) => e.target.files?.[0] && upload.mutate(e.target.files[0])} />
          </Field>
        </Card>
      )}
    </div>
  );
}
