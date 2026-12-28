/** T50: the party contacts and addresses a document was saved with. */
type GroupParty = {
  status: "captured" | "not_linked" | "legacy" | "withheld";
  partyCode?: string;
  addresses?: { id: string; purpose: string; label?: string; line1: string; line2?: string; line3?: string; place?: string; district?: string; state?: string; postOffice?: string; pin?: string }[];
  contacts?: { id: string; purpose: string; name: string; designation?: string; countryCode?: string; mobile?: string; mobile2?: string; mobile3?: string; mobile4?: string; whatsapp?: string; landline?: string; email?: string }[];
};
export type SavedParty = { phone?: string; email?: string; partySnapshot?: GroupParty };

const join = (...parts: (string | undefined)[]) => parts.filter(Boolean).join(", ");

export function PartySnapshot({ party, print = false }: { party: object; print?: boolean }) {
  const p = party as SavedParty;
  const g = p.partySnapshot;
  const own = join(p.phone, p.email);
  const addresses = g?.addresses ?? [];
  const contacts = g?.contacts ?? [];
  const note =
    g?.status === "legacy"
      ? "Saved before party contacts were kept with documents; only the details above were recorded."
      : g?.status === "withheld"
        ? "Group party contacts are shown only to people who may view parties."
        : "";
  if (!own && !addresses.length && !contacts.length && (print || !note)) return null;
  return (
    <div className={print ? "mt-0.5 text-[8pt] text-neutral-700" : "space-y-0.5 pt-1 text-[0.8125rem] text-muted-foreground"} aria-label="Saved party contacts">
      {own && <p>{own}</p>}
      {(print ? addresses.slice(0, 2) : addresses).map((a) => (
        <p key={a.id}>
          <span className="capitalize">{a.label || a.purpose}</span>: {join(a.line1, a.line2, a.line3, a.place, a.postOffice, a.district, a.state, a.pin)}
        </p>
      ))}
      {(print ? contacts.slice(0, 2) : contacts).map((c) => (
        <p key={c.id}>Contact: {join(c.name, c.designation, c.mobile && c.countryCode ? `+${c.countryCode} ${c.mobile}` : c.mobile, c.mobile2, c.mobile3, c.mobile4, c.landline, c.whatsapp && c.whatsapp !== c.mobile ? `WhatsApp ${c.whatsapp}` : undefined, c.email)}</p>
      ))}
      {!print && note && <p>{note}</p>}
    </div>
  );
}
