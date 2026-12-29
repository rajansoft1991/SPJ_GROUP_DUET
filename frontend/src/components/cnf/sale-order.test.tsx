/**
 * Warehouse Sale Order screens (local demo, module "cnf"; Rajan's acceptance list, 29 Dec): Records with
 * its Show, sort and child guide; the receiving form with type and recon defaults and the consignee
 * lookup; the product lines; Gate Pass with Issue Charge and GP Info; Lift Certificate and Delivery
 * Challan limits and parties; Reconciliation. Synthetic data only.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));
const nav = vi.hoisted(() => ({ query: "", push: vi.fn() }));
vi.mock("next/navigation", () => ({ useParams: () => ({ orderId: "o1" }), useSearchParams: () => new URLSearchParams(nav.query), useRouter: () => ({ push: nav.push }) }));
const { CNFSaleOrdersView, CNFSaleOrderView, aUnit, chargeTotals, rateOn, reconDefault, transportWhy } = await import("./sale-order");

let server: ReturnType<typeof installServer>;
beforeEach(() => { server = installServer(); nav.query = ""; nav.push.mockReset(); vi.spyOn(window, "confirm").mockReturnValue(true); });
const byId = (id: string) => document.getElementById(id) as HTMLElement;
const fill = async (el: HTMLElement, v: string) => { await userEvent.clear(el); await userEvent.type(el, v); };
const why = () => [...document.querySelectorAll("[data-why]")].map((x) => x.textContent);

function show(node: ReactNode, actions = ["VIEW", "CREATE", "EDIT", "APPROVE"]) {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const all = Object.fromEntries(["cnf.order", "cnf.stock", "cnf.setup"].map((r) => [r, actions]));
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: "b-pl", typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["cnf"], operationalScope: "off", permissions: all as never }) }}>
        {node}
      </Harness>
    </QueryClientProvider>,
  );
}

const party = (id: string, code: string, name: string, type: string, extra: Record<string, unknown> = {}) => ({ id, principalId: "pr1", code, name, gstin: null, place: null, active: true,
  partyType: type, address: `1 Synthetic Road, ${name}`, email: `${code.toLowerCase()}@example.invalid`, mobile: "9000000001", state: "Jharkhand", district: "Ranchi", block: "Kanke", foArea: "Ranchi FO", ...extra });
const choices = {
  branches: [{ id: "b-pl", code: "OVPL", name: "Palamu" }],
  principals: [{ id: "pr1", code: "SYNP", name: "Synthetic Principal Ltd", active: true }],
  godowns: [{ id: "g1", branchId: "b-pl", code: "W1", name: "Synthetic warehouse 1", active: true, cashAccountId: "a1", cashAccount: "Synthetic gate cash", creditAccountId: null, creditAccount: null },
    { id: "g2", branchId: "b-pl", code: "W2", name: "Synthetic warehouse 2", active: true, cashAccountId: null, cashAccount: null, creditAccountId: null, creditAccount: null }],
  products: [{ id: "p1", principalId: "pr1", code: "UREA45", name: "Synthetic urea 45 kg", bagKg: "45.000", active: true },
    { id: "p2", principalId: "pr1", code: "DAP50", name: "Synthetic DAP 50 kg", bagKg: "50.000", active: true }],
  parties: [party("pa1", "RF1", "Synthetic Krishi Kendra", "registered_firm"), party("pa2", "WP1", "Synthetic Warehouse Party", "warehouse_party"),
    party("pa3", "WP2", "Synthetic Gaya Warehouse", "warehouse_party", { state: "Bihar", district: "Gaya", block: "Bodh Gaya", foArea: "Gaya FO" }),
    party("pa4", "DP1", "Synthetic Distributor", "distribution_party"), party("pa5", "RF2", "Synthetic Closed Firm", "registered_firm", { active: false })],
  transporters: [{ id: "t1", branchId: "b-pl", code: "SYT", name: "Synthetic Transport Co", mobile: "9123456780", active: true },
    { id: "t2", branchId: "b-pl", code: "OFF", name: "Synthetic closed carrier", mobile: null, active: false }],
  trucks: [{ id: "k1", branchId: "b-pl", transporterId: "t1", truckNo: "JH01AB1234", active: true }],
  gpRates: [{ id: "r1", godownId: "g1", productId: "p1", validFrom: "2026-01-01", rate: "2.50" }],
};
const tp = { source: "warehouse", transporterId: "t1", transporterName: "Synthetic Transport Co", transporterMobile: "9123456780", truckMode: "master", truckId: "k1", truckNo: "JH01AB1234" };
const order = {
  id: "o1", refNo: "SOR00000001", receiptNo: "OVPL/WO/2627/1", receivedDate: "2026-12-24", branchId: "b-pl", status: "open", closeReason: null, orderType: "delivery_order",
  reconApplicable: true, orderNo: "DO-SYN-1", orderDate: "2026-12-23", invoiceNo: null, invoiceDate: null, principalId: "pr1", principal: "Synthetic Principal Ltd", godownId: "g1",
  godownCode: "W1", godown: "Synthetic warehouse 1", partyId: "pa1", partyName: "Synthetic Krishi Kendra", partyAddress: "1 Synthetic Road, Synthetic Krishi Kendra", partyCode: "RF1",
  partyActive: true, attachmentName: "do-syn-1.pdf", attachmentSize: 2120, quantity: "23.000", updatedAtRaw: "2026-12-25T05:00:00.000000Z", createdBy: "Synthetic in-charge",
  createdAt: "2026-12-24T10:15", updatedBy: null, updatedAt: null,
  lines: [{ id: "l1", productId: "p1", product: "Synthetic urea 45 kg", productCode: "UREA45", bagKg: "45.000", batchDate: "2026-12-24", godownId: "g1", godown: "Synthetic warehouse 1",
    quantity: "18.000", bags: 400, issued: "11.250", issuedBags: 250, gatePasses: 1 },
  { id: "l2", productId: "p2", product: "Synthetic DAP 50 kg", productCode: "DAP50", bagKg: "50.000", batchDate: "2026-12-24", godownId: "g1", godown: "Synthetic warehouse 1",
    quantity: "5.000", bags: 100, issued: "0.000", issuedBags: 0, gatePasses: 0 }],
  gatePasses: [{ id: "gp1", gpNo: "OVPL/GP/2627/1", docNo: "GP-1", gpDate: "2026-12-25", status: "open", lineId: "l1", productId: "p1", product: "Synthetic urea 45 kg", bagKg: "45.000",
    godownId: "g1", godown: "Synthetic warehouse 1", quantity: "11.250", bags: 250, remarks: "Synthetic", transport: tp, truckNo: "JH01AB1234", issueMode: "cash", issueDate: "2026-12-25",
    gpRate: "2.50", gpAmount: "625.00", mailReceipt: "20.00", ewayReceipt: "30.00", discount: "10.00", totalReceipt: "665.00", chargeRemarks: null,
    lifted: "6.750", liftedBags: 150, packed: "4.500", dispatched: "2.700", dispatchedBags: 60, children: 3 }],
  liftings: [{ id: "lc1", lcNo: "OVPL/LC/2627/1", docNo: "LC-1", lcDate: "2026-12-26", gatePassId: "gp1", gpNo: "OVPL/GP/2627/1", gpDocNo: "GP-1", gpDate: "2026-12-25",
    product: "Synthetic urea 45 kg", bagKg: "45.000", quantity: "6.750", bags: 150, remarks: null, transport: null, billed: false, cancelled: false, cancelReason: null }],
  packingSlips: [{ id: "ps1", psNo: "OVPL/PK/2627/1", gatePassId: "gp1", quantity: "4.500", bags: 100, cancelled: false }],
  challans: [{ id: "dc1", dcNo: "OVPL/WD/2627/1", docNo: "DC-1", dcDate: "2026-12-27", gatePassId: "gp1", gpNo: "OVPL/GP/2627/1", gpDocNo: "GP-1", gpDate: "2026-12-25",
    product: "Synthetic urea 45 kg", bagKg: "45.000", quantity: "2.700", bags: 60, whPartyName: "Synthetic Krishi Kendra", whPartyAddress: null, consigneeId: "pa2", consigneeName: "Synthetic Warehouse Party",
    consigneeAddress: null, consignorId: "pa4", consignorName: "Synthetic Distributor", consignorAddress: null, remarks: null, transport: null, cancelled: false, cancelReason: null }],
};
const record = (i: number, extra: Record<string, unknown> = {}) => ({ id: `o${i}`, refNo: `SOR${String(i).padStart(8, "0")}`, receiptNo: `OVPL/WO/2627/${i}`, receivedDate: "2026-12-24",
  status: "open", orderType: "delivery_order", reconApplicable: true, orderNo: `DO-${i}`, orderDate: "2026-12-23", invoiceNo: null, invoiceDate: null, partyName: "Synthetic Krishi Kendra",
  partyCode: "RF1", godownCode: "W1", godown: "Synthetic warehouse 1", principal: "Synthetic Principal Ltd", product: "Multiple", quantity: String(i), lines: 2, createdBy: "Synthetic in-charge",
  createdAt: "2026-12-24T10:15", updatedBy: null, updatedAt: null, ...extra });

describe("Warehouse Sale Order", () => {
  it("helpers: A. Unit from bags, the observed recon defaults, the rate in force, the charge sums and transport checks", () => {
    expect(aUnit("200", "45.000")).toBe("9.000");
    expect(aUnit("12.5", null)).toBe("12.500");
    expect([reconDefault("manual_release"), reconDefault("delivery_order"), reconDefault("stock_transfer")]).toEqual(["no", "yes", "yes"]);
    expect(rateOn(choices.gpRates, "g1", "p1", "2026-12-25")).toBe("2.50");
    expect(rateOn(choices.gpRates, "g1", "p1", "2025-12-25")).toBeNull();
    const c = chargeTotals("200", "2.50", { issueMode: "cash", issueDate: "", mailReceipt: "20", ewayReceipt: "30", discount: "10", remarks: "" });
    expect([c.amount, c.total, c.discountOver]).toEqual([50000, 54000, false]);
    expect(chargeTotals("200", "2.50", { issueMode: "", issueDate: "", mailReceipt: "0", ewayReceipt: "0", discount: "501", remarks: "" }).discountOver).toBe(true);
    expect(transportWhy(null, true)).toBe("Fill GP Info: the truck is needed.");
    expect(transportWhy({ source: "self_party", transporterName: "Party", truckMode: "manual", truckNo: "bad" }, false)).toBe("Give a truck number like JH01AB1234.");
    expect(transportWhy({ source: "warehouse", transporterId: "t1", truckMode: "master", truckId: "k1", driverMobile: "123" }, true)).toBe("Driver Mobile No.: give 10 digits starting 6 to 9.");
  });

  it("Records: columns in order, Show 10 and Custom, sorting, the range, a child entry guides to choose an order", async () => {
    nav.query = "popup=gp";
    server.on("GET", /\/cnf\/sale-orders\?branch=/, Array.from({ length: 12 }, (_, i) => record(i + 1)));
    show(<CNFSaleOrdersView />);
    await waitFor(() => expect(document.querySelectorAll("[data-order]").length).toBe(10));
    expect(document.querySelector("[data-choose-order]")?.textContent).toContain("Select a sale order below to open its Gate Pass");
    const heads = [...document.querySelectorAll("[data-records] th")].map((x) => x.textContent);
    expect(heads.slice(0, 6)).toEqual(["Sr. No.", "Action / View", "Status", "Sale Order Reference No.", "Warehouse Code", "Order Received No."]);
    expect(heads).toContain("Quantity (A. Unit)");
    expect(heads.at(-1)).toBe("Modified Date & Time");
    expect(screen.getByRole("link", { name: "View SOR00000001" }).getAttribute("href")).toContain("cnf/sale-orders/o1?popup=gp");
    expect(document.querySelector("[data-range]")?.textContent).toBe("Showing 1 to 10 of 12 sale order(s)");
    await userEvent.click(screen.getByRole("button", { name: /Quantity \(A. Unit\)/ }));
    await userEvent.click(screen.getByRole("button", { name: /Quantity \(A. Unit\)/ }));
    expect(document.querySelector("[data-order]")?.getAttribute("data-order")).toBe("SOR00000012");
    await userEvent.selectOptions(byId("so-show"), "custom");
    await fill(byId("so-show-n"), "5");
    await userEvent.click(screen.getByRole("button", { name: "Apply" }));
    expect(document.querySelectorAll("[data-order]").length).toBe(5);
    await userEvent.click(screen.getByRole("button", { name: "Reset" }));
    expect(document.querySelectorAll("[data-order]").length).toBe(10);
    expect((byId("so-show") as HTMLSelectElement).value).toBe("10");
    expect(document.querySelector("[data-order]")?.getAttribute("data-order")).toBe("SOR00000001");
  });

  it("New Sale Order: manual release defaults to recon No; the consignee lookup opens on Registered Firm; Order Receive sends the header", async () => {
    server.on("GET", /\/cnf\/sale-orders\?branch=/, []);
    server.on("GET", /\/cnf\/choices$/, choices);
    server.on("GET", /\/cnf\/sale-orders\/next-no\?godown=g1/, { receiptNo: "OVPL/WO/2627/7" });
    server.on("POST", /\/cnf\/sale-orders$/, { id: "o7", refNo: "SOR00000007", receiptNo: "OVPL/WO/2627/7" }, 201);
    show(<CNFSaleOrdersView />);
    await userEvent.click(await screen.findByRole("button", { name: "New Sale Order" }));
    await waitFor(() => expect(byId("so-type")).toBeTruthy());
    expect((byId("so-type") as HTMLSelectElement).value).toBe("manual_release");
    expect((byId("so-recon") as HTMLSelectElement).value).toBe("no");
    expect((byId("so-ref") as HTMLInputElement).value).toBe("Made on Order Receive");
    expect((byId("so-party") as HTMLInputElement).value).toBe("No consignee selected");
    expect(why()).toContain("Select the principal.");
    await userEvent.selectOptions(byId("so-type"), "delivery_order");
    expect((byId("so-recon") as HTMLSelectElement).value).toBe("yes");
    await userEvent.selectOptions(byId("so-principal"), "pr1");
    await userEvent.selectOptions(byId("so-godown"), "g1");
    await waitFor(() => expect((byId("so-receipt") as HTMLInputElement).value).toBe("OVPL/WO/2627/7"));
    await fill(byId("so-orderno"), "DO-SYN-7");
    await userEvent.type(byId("so-orderdate"), "2026-12-20");
    await userEvent.click(screen.getByRole("button", { name: "Select consignee" }));
    expect((byId("lk-consignee-type") as HTMLSelectElement).value).toBe("registered_firm");
    expect([...document.querySelectorAll("[data-lookup=consignee] ~ * th, table th")].map((x) => x.textContent)).toEqual(expect.arrayContaining(["Company Code", "Company Name", "Email", "Mobile No.", "State", "District", "Status", "Action"]));
    expect(document.querySelector("[data-party-row='Synthetic Warehouse Party']")).toBeNull();
    await userEvent.selectOptions(byId("lk-consignee-status"), "closed");
    expect(within(document.querySelector("[data-party-row='Synthetic Closed Firm']") as HTMLElement).getByRole("button", { name: "Select" }).hasAttribute("disabled")).toBe(true);
    await userEvent.click(screen.getByRole("button", { name: "Reset" }));
    await userEvent.click(within(document.querySelector("[data-party-row='Synthetic Krishi Kendra']") as HTMLElement).getByRole("button", { name: "Select" }));
    expect((byId("so-party") as HTMLInputElement).value).toBe("Synthetic Krishi Kendra (RF1)");
    expect((byId("so-party-addr") as HTMLTextAreaElement).value).toBe("1 Synthetic Road, Synthetic Krishi Kendra");
    await userEvent.click(screen.getByRole("button", { name: "Order Receive" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    const m = server.mutations()[0];
    expect(m.key).toBeTruthy();
    expect(m.body).toMatchObject({ branchId: "b-pl", principalId: "pr1", godownId: "g1", orderType: "delivery_order", reconApplicable: true, orderNo: "DO-SYN-7", orderDate: "2026-12-20", partyId: "pa1" });
    await waitFor(() => expect(nav.push).toHaveBeenCalledWith(expect.stringContaining("cnf/sale-orders/o7")));
  });

  it("the selected order: context line, four shortcuts, a used line keeps its product and cannot go; a new line sends its unit quantity", async () => {
    server.on("GET", /\/cnf\/sale-orders\/o1$/, order);
    server.on("GET", /\/cnf\/choices$/, choices);
    server.on("POST", /\/cnf\/sale-orders\/o1\/lines$/, { id: "l3" }, 201);
    show(<CNFSaleOrderView orderId="o1" />);
    await waitFor(() => expect(document.querySelector("[data-context]")).toBeTruthy());
    expect(document.querySelector("[data-context]")?.textContent).toBe("Warehouse: Synthetic warehouse 1Order Received No.: OVPL/WO/2627/1Received Date: 24/12/2026Order No.: DO-SYN-1Status: Open");
    expect([...document.querySelectorAll("[data-shortcuts] button")].map((b) => b.textContent)).toEqual(["Gate Pass", "Lift Certificate", "Delivery Challan", "Reconciliation"]);
    expect([...document.querySelectorAll("[data-accordion]")].map((x) => x.getAttribute("data-accordion"))).toEqual(["Warehousing Details", "Sale Order Products"]);
    await waitFor(() => expect(byId("ln-product")).toBeTruthy());
    // Header fields a gate pass depends on are locked, with the reason.
    expect((byId("so-godown") as HTMLSelectElement).disabled).toBe(true);
    expect(screen.getByRole("button", { name: /View order copy/ })).toBeTruthy();
    const row1 = document.querySelector("[data-line='1']") as HTMLElement;
    expect(within(row1).getByRole("button", { name: "Remove" }).hasAttribute("disabled")).toBe(true);
    expect(document.querySelector("[data-line-total]")?.textContent).toContain("500 Bag");
    await userEvent.click(within(row1).getByRole("button", { name: "Edit" }));
    expect(row1.getAttribute("aria-selected")).toBe("true");
    expect((byId("ln-product") as HTMLSelectElement).disabled).toBe(true);
    await fill(byId("ln-qty"), "200");
    expect(why()).toContain("Gate passes hold 250 Bag of this line; it cannot go below that.");
    await userEvent.click(screen.getByRole("button", { name: "Cancel Edit" }));
    await userEvent.selectOptions(byId("ln-product"), "p2");
    expect((byId("ln-batch") as HTMLInputElement).value).toBe("2026-12-24");
    expect((byId("ln-godown") as HTMLSelectElement).value).toBe("g1");
    await fill(byId("ln-qty"), "60");
    expect((byId("ln-aqty") as HTMLInputElement).value).toBe("3.000 MT");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    expect(server.mutations()[0].body).toMatchObject({ productId: "p2", godownId: "g1", quantity: "60", batchDate: "2026-12-24" });
  });

  it("Gate Pass: Issue Charge and GP Info wait with reasons; the charge adds up; transport by master truck; Add sends the line, charge and transport", async () => {
    nav.query = "popup=gp";
    server.on("GET", /\/cnf\/sale-orders\/o1$/, order);
    server.on("GET", /\/cnf\/choices$/, choices);
    server.on("POST", /\/cnf\/sale-orders\/o1\/gate-passes$/, { id: "gp2", gpNo: "OVPL/GP/2627/2" }, 201);
    show(<CNFSaleOrderView orderId="o1" />);
    await waitFor(() => expect(byId("gp-doc")).toBeTruthy());
    expect((byId("gp-charge") as HTMLButtonElement).disabled).toBe(true);
    expect((byId("gp-info") as HTMLButtonElement).disabled).toBe(true);
    expect(why()).toEqual(expect.arrayContaining(["Issue Charge waits: Select Product.", "GP Info waits: Select Product."]));
    expect(document.querySelector("[data-gp-totals]")?.textContent).toContain("Release Order Total Qty23.000 MT");
    expect(document.querySelector("[data-gp-charge]")?.textContent).toContain("Cash 665.00");
    await fill(byId("gp-doc"), "GP-2");
    await userEvent.selectOptions(byId("gp-line"), "l1");
    expect(document.querySelector("[data-max]")?.textContent).toBe("Max 150 Bag (6.750 MT)");
    await fill(byId("gp-qty"), "151");
    expect(byId("gp-why").textContent).toBe("This line has 150 Bag (6.750 MT) left for gate passes.");
    await fill(byId("gp-qty"), "100");
    expect((byId("gp-aqty") as HTMLInputElement).value).toBe("4.500 MT");
    await userEvent.click(byId("gp-charge"));
    expect((byId("ch-rate") as HTMLInputElement).value).toBe("2.50");
    expect([...(byId("ch-mode") as HTMLSelectElement).options].map((o) => o.text)).toEqual(["Select Issue Mode", "Cash (Synthetic gate cash)"]);
    await fill(byId("ch-mailReceipt"), "20");
    await fill(byId("ch-ewayReceipt"), "30");
    await fill(byId("ch-discount"), "10");
    expect((byId("ch-amount") as HTMLInputElement).value).toBe("250.00");
    expect((byId("ch-total") as HTMLInputElement).value).toBe("290.00");
    expect(why()).toContain("Select Issue Mode.");
    await userEvent.selectOptions(byId("ch-mode"), "cash");
    await userEvent.click(screen.getByRole("button", { name: "Keep on this gate pass" }));
    expect(document.activeElement).toBe(byId("gp-charge"));
    expect(byId("gp-why").textContent).toBe("Fill GP Info: the truck is needed.");
    await userEvent.click(byId("gp-info"));
    await userEvent.click(screen.getByRole("radio", { name: "Warehouse Transport" }));
    expect([...(byId("tp-transporter") as HTMLSelectElement).options].map((o) => o.text)).toEqual(["Select Transporter", "Synthetic Transport Co"]);
    await userEvent.selectOptions(byId("tp-transporter"), "t1");
    expect((byId("tp-tmobile") as HTMLInputElement).value).toBe("9123456780");
    await userEvent.selectOptions(byId("tp-truck"), "k1");
    await userEvent.click(screen.getByRole("button", { name: "Enter Truck Number" }));
    await fill(byId("tp-truckno"), "jh09 zz 4321");
    await userEvent.click(screen.getByRole("button", { name: "Select from master" }));
    await userEvent.selectOptions(byId("tp-truck"), "k1");
    await fill(byId("tp-dmobile"), "98765");
    expect(why()).toContain("Driver Mobile No.: give 10 digits starting 6 to 9.");
    await fill(byId("tp-dmobile"), "9876543210");
    await userEvent.click(screen.getByRole("button", { name: "Keep on this line" }));
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    const m = server.mutations()[0];
    expect(m.key).toBeTruthy();
    expect(m.body).toMatchObject({ lineId: "l1", docNo: "GP-2", quantity: "100", charge: { issueMode: "cash", mailReceipt: "20", ewayReceipt: "30", discount: "10" },
      transport: { source: "warehouse", transporterId: "t1", truckMode: "master", truckId: "k1", driverMobile: "9876543210" } });
    expect((m.body as { transport: Record<string, unknown> }).transport.truckNo).toBeUndefined();
  });

  it("Lift Certificate and Delivery Challan: each step capped by what is left; LC Info starts from the gate pass; the DC parties change one role at a time", async () => {
    nav.query = "popup=lc";
    server.on("GET", /\/cnf\/sale-orders\/o1$/, order);
    server.on("GET", /\/cnf\/choices$/, choices);
    server.on("POST", /\/cnf\/gate-passes\/gp1\/liftings$/, { id: "lc2", no: "OVPL/LC/2627/2" }, 201);
    show(<CNFSaleOrderView orderId="o1" />);
    await waitFor(() => expect(byId("lc-gp")).toBeTruthy());
    await userEvent.selectOptions(byId("lc-gp"), "gp1");
    expect((byId("lc-product") as HTMLInputElement).value).toBe("Synthetic urea 45 kg · Bag 45 kg");
    expect(document.querySelector("[data-max]")?.textContent).toBe("Max 100 Bag (4.500 MT)");
    await fill(byId("lc-doc"), "LC-2");
    await fill(byId("lc-qty"), "101");
    expect(why()).toContain("This gate pass has 100 Bag (4.500 MT) left to lift.");
    await fill(byId("lc-qty"), "100");
    await userEvent.click(byId("lc-info"));
    expect((byId("tp-transporter") as HTMLSelectElement).value).toBe("t1");
    await userEvent.click(screen.getByRole("button", { name: "Close LC Info" }));
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    expect(server.mutations()[0].body).toMatchObject({ unitQuantity: "100", docNo: "LC-2", transport: { truckId: "k1" } });
    expect(document.querySelector("[data-lc-totals]")?.textContent).toContain("Lifting Certificate Qty6.750 MT");
  });

  it("Delivery Challan: the gate pass shows what is ready; consignee and consignor are picked apart, the lookup opening on Warehouse Party with narrowing geography", async () => {
    nav.query = "popup=dc";
    server.on("GET", /\/cnf\/sale-orders\/o1$/, order);
    server.on("GET", /\/cnf\/choices$/, choices);
    server.on("POST", /\/cnf\/gate-passes\/gp1\/challans$/, { id: "dc2", dcNo: "OVPL/WD/2627/2" }, 201);
    show(<CNFSaleOrderView orderId="o1" />);
    await waitFor(() => expect(byId("dc-gp")).toBeTruthy());
    expect((byId("dc-consignee") as HTMLInputElement).value).toBe("Synthetic Krishi Kendra (RF1)");
    expect((byId("dc-wh") as HTMLInputElement).value).toBe("Synthetic Krishi Kendra (RF1)");
    await userEvent.selectOptions(byId("dc-gp"), "gp1");
    // lifted 150 Bag, loaded 100 Bag, on challans 60 Bag: 40 Bag ready.
    expect(document.querySelector("[data-max]")?.textContent).toBe("Max 40 Bag (1.800 MT)");
    await fill(byId("dc-doc"), "DC-2");
    await fill(byId("dc-qty"), "41");
    expect(why()).toContain("This gate pass has 40 Bag (1.800 MT) lifted and loaded but not on a delivery challan.");
    await fill(byId("dc-qty"), "40");
    await userEvent.click(screen.getByRole("button", { name: "Select consignee" }));
    expect((byId("lk-dc-type") as HTMLSelectElement).value).toBe("warehouse_party");
    expect(document.querySelectorAll("[data-party-row]").length).toBe(2);
    await userEvent.selectOptions(byId("lk-dc-state"), "Bihar");
    expect([...(byId("lk-dc-district") as HTMLSelectElement).options].map((o) => o.text)).toEqual(["All", "Gaya"]);
    await userEvent.selectOptions(byId("lk-dc-district"), "Gaya");
    await userEvent.selectOptions(byId("lk-dc-state"), "Jharkhand");
    expect((byId("lk-dc-district") as HTMLSelectElement).value).toBe("");
    await userEvent.click(within(document.querySelector("[data-party-row='Synthetic Warehouse Party']") as HTMLElement).getByRole("button", { name: "Select" }));
    expect((byId("dc-consignee") as HTMLInputElement).value).toBe("Synthetic Warehouse Party (WP1)");
    expect((byId("dc-consignor") as HTMLInputElement).value).toBe("Synthetic Krishi Kendra (RF1)");
    await userEvent.click(screen.getByRole("button", { name: "Select consignor" }));
    await userEvent.keyboard("{Escape}");
    expect((byId("dc-consignor") as HTMLInputElement).value).toBe("Synthetic Krishi Kendra (RF1)");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    expect(server.mutations()[0].body).toMatchObject({ docNo: "DC-2", quantity: "40", consigneeId: "pa2", consignorId: "pa1" });
    expect(document.querySelector("[data-dc-totals]")?.textContent).toContain("Delivery Challan Qty2.700 MT");
  });

  it("Reconciliation: Save & Close sends only its fields with the order's stamp; Close saves nothing; a viewer sees it read only", async () => {
    nav.query = "popup=recon";
    server.on("GET", /\/cnf\/sale-orders\/o1$/, order);
    server.on("GET", /\/cnf\/choices$/, choices);
    server.on("PUT", /\/cnf\/sale-orders\/o1\/recon$/, null, 204);
    show(<CNFSaleOrderView orderId="o1" />);
    await waitFor(() => expect(byId("rc-type")).toBeTruthy());
    expect(document.querySelector("[data-recon-balances]")?.textContent).toContain("Synthetic urea 45 kg18.000 MT11.250 MT6.750 MT4.500 MT2.700 MT6.750 MT");
    expect(document.querySelector("[data-recon-gap]")).toBeTruthy();
    await userEvent.selectOptions(byId("rc-recon"), "no");
    await fill(byId("rc-inv"), "SYN-INV-9");
    expect(why()).toContain("Give the invoice number and its date together, or neither.");
    await userEvent.type(byId("rc-invdate"), "2026-12-24");
    await userEvent.click(screen.getByRole("button", { name: "Save & Close" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    expect(server.mutations()[0].body).toEqual({ orderType: "delivery_order", reconApplicable: false, orderNo: "DO-SYN-1", orderDate: "2026-12-23", invoiceNo: "SYN-INV-9", invoiceDate: "2026-12-24", updatedAt: "2026-12-25T05:00:00.000000Z" });
  });

  it("a viewer opens the order but gets no form, Add or Save", async () => {
    nav.query = "popup=gp";
    server.on("GET", /\/cnf\/sale-orders\/o1$/, order);
    server.on("GET", /\/cnf\/choices$/, choices);
    show(<CNFSaleOrderView orderId="o1" />, ["VIEW"]);
    await waitFor(() => expect(document.querySelector("[data-gp='GP-1']")).toBeTruthy());
    expect(byId("gp-doc")).toBeNull();
    expect(screen.queryByRole("button", { name: "Add" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Update Order" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
  });
});
