/**
 * Sales invoice lines keep HSN, unit, alt unit and GST off the entry screen. Quantity can be
 * typed in the item unit or the alternate unit; the other quantity fills from the item's factor.
 * Synthetic data only.
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { saveContext } from "@/lib/operational-context";
import { branchRights, docOptions } from "@/test/forms";
import { installServer } from "@/test/server";
import { me, T, world } from "@/test/world";

const h = vi.hoisted(() => ({ me: null as unknown, perms: null as unknown }));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn(), back: vi.fn(), prefetch: vi.fn() }),
  useParams: () => ({ companyId: "c-sdfa" }),
  usePathname: () => "/c/c-sdfa/new",
  useSearchParams: () => new URLSearchParams(),
}));
vi.mock("@/lib/session", () => ({
  useMe: () => ({ data: h.me, error: null, refetch: vi.fn() }),
  usePermissions: () => ({ data: h.perms, error: null, refetch: vi.fn() }),
  PreferencesSync: () => null,
  rememberCompany: vi.fn(),
}));
vi.mock("@/lib/preferences", () => ({ usePreferences: () => ({ prefs: { layout: "horizontal", sidebarCollapsed: false } }) }));
vi.mock("@/components/shell/top-nav", async () => {
  const { ContextSelector } = await import("@/components/shell/context-selector");
  return { TopNav: () => <ContextSelector /> };
});
vi.mock("@/components/shell/horizontal-menu", () => ({ HorizontalMenu: () => null }));
vi.mock("@/components/shell/sidebar", () => ({ Sidebar: () => null, MobileNav: () => null, SIDEBAR_WIDTH: "", SIDEBAR_WIDTH_COLLAPSED: "" }));
vi.mock("@/components/shell/appearance", () => ({ Customizer: () => null }));
vi.mock("@/components/shell/command-palette", () => ({ CommandPalette: () => null }));

const { AppShell } = await import("@/components/shell/app-shell");
const { InvoiceFormView } = await import("@/components/sales/invoice-form");

const ALL = ["VIEW", "CREATE", "EDIT", "APPROVE"] as const;
const item = { id: "i1", code: "ITM", name: "Synthetic cement", hsn: "2523", unit: "KGS", rate: "10.00", gstRate: "18.00", altUnit: "BAG", altFactor: "50", kind: "goods" };
const noStock = { id: "i2", code: "NOSTK", name: "No stock cement", hsn: "2523", unit: "KGS", rate: "12.00", gstRate: "18.00", kind: "goods" };
const service = { id: "s1", code: "SRV", name: "Site service", hsn: "9983", unit: "JOB", rate: "500.00", gstRate: "18.00", kind: "service" };
const customer = { id: "cu1", code: "CU1", name: "Synthetic customer", gstin: "", stateCode: "20", state: "Jharkhand", address: { line1: "", line2: "", city: "", postalCode: "" }, email: "", phone: "", creditDays: 0, isActive: true, createdAt: "", updatedAt: null, invoices: 0 };

function show() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <AppShell><InvoiceFormView /></AppShell>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  const w = world();
  h.me = me([w.sdfa]);
  h.perms = branchRights(w.sdfa, "sales.invoice", { "b-pl": [...ALL] }, { operationalScope: "enforce" });
  const server = installServer();
  server.on("GET", /\/sales\/invoices\/options$/, docOptions(w.sdfa, { "b-pl": [...ALL] }, true));
  server.on("GET", /\/sales\/invoices\/customers\?q=/, { items: [customer] });
  server.on("GET", /\/sales\/invoices\/items\?q=/, { items: [item, noStock, service] });
  server.on("GET", /\/sales\/invoices\/vehicles\?q=/, { items: [{ id: "MH12AB1234", vehicleNo: "MH12AB1234" }] });
  server.on("GET", /\/inventory\/godown-stock\?/, { rows: [
    { itemId: "i1", godownId: "g1", godownCode: "MAIN", quantity: "200", unassigned: false },
    { itemId: "i2", godownId: "g1", godownCode: "MAIN", quantity: "0", unassigned: false },
  ] });
  server.on("GET", /\/places\/godowns\?/, { godowns: [{ id: "g1", code: "MAIN", name: "Main godown", active: true }] });
  server.on("GET", /\/pick-options\/i1$/, { itemId: "i1", unit: "KGS", productId: null, manufacturerRequired: false, manufacturers: [], units: [{ code: "KGS", name: "KGS", factor: "1", source: "item" }] });
  server.otherwise({ rows: [], items: [], total: 0 });
  saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
  localStorage.removeItem("spj-invoice-line-mode:u1");
});

describe("sales invoice line master fields", () => {
  it("hides HSN, unit, alt unit and GST on the form and converts quantity both ways", async () => {
    const u = userEvent.setup();
    show();
    expect(await screen.findByRole("button", { name: "Data line" })).toBeTruthy();
    const desc = await screen.findByLabelText("New line description");
    expect((desc as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByRole("button", { name: "Pick from stock" }) as HTMLButtonElement).disabled).toBe(true);
    await u.click(screen.getByRole("button", { name: "Add" }));
    expect(screen.queryByTestId("saved-lines")).toBeNull();
    expect(screen.getByText("Choose a customer first.")).toBeTruthy();
    await userEvent.setup().click(screen.getByRole("combobox", { name: /customer/i }));
    await userEvent.setup().type(screen.getByRole("combobox", { name: /customer/i }), "CU1");
    await userEvent.setup().click(await screen.findByRole("option", { name: /Synthetic customer/ }));
    expect((screen.getByLabelText("New line description") as HTMLInputElement).disabled).toBe(false);
    expect(screen.getByRole("button", { name: "Pick from stock" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Data line" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Add" })).toBeTruthy();
    expect(screen.queryByLabelText("New line HSN or SAC code")).toBeNull();
    expect(screen.queryByLabelText("New line unit")).toBeNull();
    expect(screen.queryByLabelText("New line GST rate")).toBeNull();
    expect(screen.queryByLabelText("New line alternate unit")).toBeNull();
    expect(screen.queryByText("HSN/SAC")).toBeNull();
    expect((screen.getByLabelText("New line alternate quantity") as HTMLInputElement).readOnly).toBe(true);
    expect((screen.getByLabelText("New line alternate quantity") as HTMLInputElement).tabIndex).toBe(-1);
    expect(screen.queryByLabelText("New line discount percent")).toBeNull();
    expect(screen.getByText("Warehouse")).toBeTruthy();
    expect(screen.getByText("Godown")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Dispatch" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Info" })).toBeTruthy();
    await u.click(desc);
    await u.type(desc, "ITM");
    await u.click(await screen.findByText("Synthetic cement"));
    expect((screen.getByLabelText("New line rate") as HTMLInputElement).value).toBe("10.00");
    await waitFor(() => expect((screen.getByLabelText("New line godown") as HTMLInputElement).value).toBe("Main godown"));
    expect((screen.getByLabelText("New line godown") as HTMLInputElement).readOnly).toBe(true);
    expect((screen.getByLabelText("New line warehouse") as HTMLInputElement).readOnly).toBe(true);
    const qty = screen.getByLabelText("New line quantity") as HTMLInputElement;
    await u.clear(qty);
    await u.type(qty, "100");
    await waitFor(() => expect((screen.getByLabelText("New line alternate quantity") as HTMLInputElement).value).toBe("2"));
    const alt = screen.getByLabelText("New line alternate quantity") as HTMLInputElement;
    await u.click(alt);
    expect((screen.getByLabelText("New line quantity") as HTMLInputElement).readOnly).toBe(true);
    expect(alt.readOnly).toBe(false);
    await u.clear(alt);
    await u.type(alt, "3");
    await waitFor(() => expect((screen.getByLabelText("New line quantity") as HTMLInputElement).value).toBe("150"));
    const taxable = screen.getByLabelText("New line taxable") as HTMLInputElement;
    expect(taxable.readOnly).toBe(true);
    await u.click(taxable);
    expect((screen.getByLabelText("New line taxable") as HTMLInputElement).readOnly).toBe(false);
    await u.clear(screen.getByLabelText("New line taxable"));
    await u.type(screen.getByLabelText("New line taxable"), "1500");
    await waitFor(() => expect((screen.getByLabelText("New line rate") as HTMLInputElement).value).toBe("10.00"));
    expect(screen.queryByTestId("saved-lines")).toBeNull();
    await u.click(screen.getByRole("button", { name: "Add" }));
    const saved = await screen.findByTestId("saved-lines");
    expect(saved.textContent).toContain("Sr.");
    expect(saved.textContent).toContain("Action");
    expect(saved.textContent).toContain("Synthetic cement");
    expect(saved.textContent).toContain("150");
    expect(saved.textContent).toContain("Grand total");
    expect([...saved.querySelectorAll("th")].map((th) => th.textContent)).not.toContain("Tax amount");
    expect([...saved.querySelectorAll("th")].map((th) => th.textContent)).not.toContain("Disc %");
    expect([...saved.querySelectorAll("th")].map((th) => th.textContent)).toContain("Warehouse");
    expect([...saved.querySelectorAll("th")].map((th) => th.textContent)).toContain("Godown");
    expect(saved.querySelector("[aria-label='Info']")).toBeTruthy();
    const savedRow = saved.querySelector("tbody tr");
    expect((saved.querySelector("[aria-label='Saved line 1 godown']") as HTMLInputElement).value).toBe("Main godown");
    const foot = saved.querySelector("tfoot");
    expect(foot?.textContent).toContain("150");
    expect(foot?.textContent).toContain("3");
    expect(foot?.textContent).toContain("1,500.00");
    expect(foot?.querySelector("[aria-label='Info']")).toBeNull();
    const infoButton = saved.querySelector("[aria-label='Info']") as HTMLElement;
    await u.hover(infoButton);
    expect((screen.getByLabelText("Item Or Description") as HTMLInputElement).value).toBe("Synthetic cement");
    expect((screen.getByLabelText("Disc %") as HTMLInputElement).readOnly).toBe(true);
    expect((screen.getByLabelText("Disc %") as HTMLInputElement).className).toContain("bg-muted");
    expect((screen.getByLabelText("Disc %") as HTMLInputElement).className).toContain("opacity-50");
    expect(screen.getAllByLabelText("Add Amount").every((el) => (el as HTMLInputElement).readOnly)).toBe(true);
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
    expect(screen.queryByText(/^Tax amount:/)).toBeNull();
    expect(screen.queryByText(/^With GST:/)).toBeNull();
    await u.unhover(infoButton);
    expect(screen.queryByLabelText("Item Or Description")).toBeNull();
    await u.click(infoButton);
    expect((screen.getByLabelText("Item Or Description") as HTMLInputElement).value).toBe("Synthetic cement");
    expect((screen.getByLabelText("Item Or Description") as HTMLInputElement).readOnly).toBe(true);
    expect((screen.getByLabelText("Warehouse") as HTMLInputElement).readOnly).toBe(true);
    expect((screen.getByLabelText("Godown") as HTMLInputElement).value).toBe("Main godown");
    expect((screen.getByLabelText("Godown") as HTMLInputElement).readOnly).toBe(true);
    expect((screen.getByLabelText("Qty") as HTMLInputElement).value).toBe("150");
    expect((screen.getByLabelText("Alt Qty") as HTMLInputElement).value).toBe("3");
    expect((screen.getByLabelText("Rate") as HTMLInputElement).value).toBe("10.00");
    expect((screen.getByLabelText("Disc %") as HTMLInputElement).value).toBe("0.00");
    expect((screen.getByLabelText("Taxable Value") as HTMLInputElement).value).toBe("1,500.00");
    expect((screen.getByLabelText("Qty") as HTMLInputElement).readOnly).toBe(true);
    expect((screen.getByLabelText("Alt Qty") as HTMLInputElement).readOnly).toBe(true);
    expect((screen.getByLabelText("Rate") as HTMLInputElement).readOnly).toBe(true);
    expect((screen.getByLabelText("Taxable Value") as HTMLInputElement).readOnly).toBe(true);
    expect(screen.getAllByLabelText("Add Amount").map((el) => (el as HTMLInputElement).value)).toEqual(["0.00", "0.00"]);
    expect((screen.getByLabelText("Less Freight amount") as HTMLInputElement).value).toBe("0.00");
    expect((screen.getByLabelText("Less Other Amount") as HTMLInputElement).value).toBe("0.00");
    expect(screen.queryByLabelText("Rounding Off")).toBeNull();
    expect((screen.getByLabelText("Total Taxable Amount") as HTMLInputElement).value).toBe("1,500.00");
    await u.click(screen.getByLabelText("Disc %"));
    await u.type(screen.getByLabelText("Disc %"), "10");
    expect((screen.getByLabelText("Taxable Value") as HTMLInputElement).value).toBe("1,350.00");
    expect((screen.getByLabelText("Total Taxable Amount") as HTMLInputElement).value).toBe("1,350.00");
    expect((screen.getByLabelText("Total Tax") as HTMLInputElement).value).toBe("243.00");
    expect((screen.getByLabelText("Grand Total Amount") as HTMLInputElement).value).toBe("1,593.00");
    await u.clear(screen.getByLabelText("Disc %"));
    await u.type(screen.getByLabelText("Disc %"), "0");
    expect((screen.getByLabelText("Taxable Value") as HTMLInputElement).value).toBe("1,500.00");
    expect(screen.getAllByLabelText("Add Amount").every((el) => !(el as HTMLInputElement).readOnly)).toBe(true);
    expect((screen.getByLabelText("Less Freight amount") as HTMLInputElement).readOnly).toBe(false);
    expect((screen.getByLabelText("Less Other Amount") as HTMLInputElement).readOnly).toBe(false);
    expect((screen.getByLabelText("Total Taxable Amount") as HTMLInputElement).readOnly).toBe(true);
    expect(screen.queryByText("On")).toBeNull();
    expect(screen.queryByText("Off")).toBeNull();
    expect(screen.queryByText(/^Disc %:/)).toBeNull();
    expect(screen.queryByText(/^Tax amount:/)).toBeNull();
    expect(screen.queryByText(/^With GST:/)).toBeNull();
    const addAmounts = screen.getAllByLabelText("Add Amount");
    await u.click(addAmounts[0]);
    expect((addAmounts[0] as HTMLInputElement).value).toBe("");
    await u.type(addAmounts[0], "25");
    await u.click(addAmounts[1]);
    await u.type(addAmounts[1], "15");
    await u.clear(screen.getByLabelText("Less Freight amount"));
    await u.type(screen.getByLabelText("Less Freight amount"), "10");
    await u.clear(screen.getByLabelText("Less Other Amount"));
    await u.type(screen.getByLabelText("Less Other Amount"), "5");
    expect((screen.getByLabelText("Total Taxable Amount") as HTMLInputElement).value).toBe("1,525.00");
    expect((screen.getByLabelText("CGST (Central Tax)") as HTMLInputElement).value).toBe("137.25");
    expect((screen.getByLabelText("SGST (State Tax)") as HTMLInputElement).value).toBe("137.25");
    expect((screen.getByLabelText("Total Tax") as HTMLInputElement).value).toBe("274.50");
    expect((screen.getByLabelText("Grand Total Amount") as HTMLInputElement).value).toBe("1,800.00");
    await u.click(screen.getByRole("button", { name: "Save" }));
    await u.click(saved.querySelector("[aria-label='Info']") as HTMLElement);
    expect(screen.getAllByLabelText("Add Amount").map((el) => (el as HTMLInputElement).value)).toEqual(["25", "15"]);
    expect((screen.getByLabelText("Less Freight amount") as HTMLInputElement).value).toBe("10");
    expect((screen.getByLabelText("Less Other Amount") as HTMLInputElement).value).toBe("5");
    expect(screen.queryByLabelText("Rounding Off")).toBeNull();
    expect(screen.getByLabelText("Add Tax").getAttribute("data-state")).toBe("checked");
    expect((screen.getByLabelText("Total Taxable Amount") as HTMLInputElement).value).toBe("1,525.00");
    expect((screen.getByLabelText("Total Tax") as HTMLInputElement).value).toBe("274.50");
    expect((screen.getByLabelText("Grand Total Amount") as HTMLInputElement).value).toBe("1,800.00");
    expect((screen.getByLabelText("CGST (Central Tax)") as HTMLInputElement).readOnly).toBe(true);
    expect((screen.getByLabelText("SGST (State Tax)") as HTMLInputElement).readOnly).toBe(true);
    expect((screen.getByLabelText("IGST (Integrated Tax)") as HTMLInputElement).readOnly).toBe(true);
    await u.dblClick(screen.getByLabelText("CGST (Central Tax)"));
    expect((screen.getByLabelText("CGST (Central Tax)") as HTMLInputElement).readOnly).toBe(false);
    await u.clear(screen.getByLabelText("CGST (Central Tax)"));
    await u.type(screen.getByLabelText("CGST (Central Tax)"), "140");
    expect((screen.getByLabelText("SGST (State Tax)") as HTMLInputElement).value).toBe("140");
    expect((screen.getByLabelText("Total Tax") as HTMLInputElement).value).toBe("280.00");
    expect((screen.getByLabelText("Grand Total Amount") as HTMLInputElement).value).toBe("1,805.00");
    await u.click(screen.getByLabelText("Add Tax"));
    expect(screen.queryByLabelText("CGST (Central Tax)")).toBeNull();
    expect(screen.queryByLabelText("Total Tax")).toBeNull();
    expect(screen.queryByLabelText("Grand Total Amount")).toBeNull();
    await u.click(screen.getByRole("button", { name: "Save" }));
    await u.click(saved.querySelector("[aria-label='Info']") as HTMLElement);
    expect(screen.getByLabelText("Add Tax").getAttribute("data-state")).toBe("unchecked");
    expect(screen.queryByLabelText("Total Tax")).toBeNull();
    expect(screen.queryByText(/^Tax amount:/)).toBeNull();
    expect(screen.queryByText(/^With GST:/)).toBeNull();
    expect(screen.getByLabelText("Disc %")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Save" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Close" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Clear" }).querySelector("svg")).toBeNull();
    await u.click(screen.getByRole("button", { name: "Close" }));
    expect(saved.textContent).not.toContain("HSN/SAC");
    expect(saved.textContent).not.toContain("Alt unit");
    expect((screen.getByLabelText("New line description") as HTMLInputElement).value).toBe("");
    await u.click(screen.getByRole("button", { name: "Edit line 1" }));
    expect((screen.getByLabelText("New line description") as HTMLInputElement).value).toBe("Synthetic cement");
    expect((screen.getByLabelText("New line quantity") as HTMLInputElement).value).toBe("150");
    expect(screen.getByRole("button", { name: "Update" })).toBeTruthy();
    const editQty = screen.getByLabelText("New line quantity") as HTMLInputElement;
    if (editQty.readOnly) await u.click(editQty);
    await u.clear(editQty);
    await u.type(editQty, "50");
    await u.click(screen.getByRole("button", { name: "Update" }));
    expect((await screen.findByTestId("saved-lines")).textContent).toContain("50");
    expect(screen.getByRole("button", { name: "Add" })).toBeTruthy();
    await u.click(screen.getByRole("button", { name: "Delete line 1" }));
    expect(screen.queryByTestId("saved-lines")).toBeNull();
  });

  it("hides goods with no godown stock, shows them disabled while searching, and still lists services", async () => {
    const u = userEvent.setup();
    show();
    await userEvent.setup().click(await screen.findByRole("combobox", { name: /customer/i }));
    await userEvent.setup().type(screen.getByRole("combobox", { name: /customer/i }), "CU1");
    await userEvent.setup().click(await screen.findByRole("option", { name: /Synthetic customer/ }));
    const desc = await screen.findByLabelText("New line description");
    await u.click(desc);
    expect(await screen.findByRole("option", { name: /Synthetic cement/ })).toBeTruthy();
    expect(screen.getByRole("option", { name: /Site service/ })).toBeTruthy();
    expect(screen.queryByRole("option", { name: /No stock cement/ })).toBeNull();
    await u.type(desc, "No stock");
    const blocked = await screen.findByRole("option", { name: /No stock cement/ });
    expect(blocked.getAttribute("aria-disabled")).toBe("true");
    await u.click(blocked);
    expect((screen.getByLabelText("New line rate") as HTMLInputElement).value).toBe("");
    await u.clear(desc);
    await u.click(desc);
    await u.click(await screen.findByRole("option", { name: /Site service/ }));
    expect((screen.getByLabelText("New line rate") as HTMLInputElement).value).toBe("500.00");
    expect((screen.getByLabelText("New line godown") as HTMLInputElement).value).toBe("");
    await u.click(screen.getByRole("button", { name: "Data line" }));
    expect(screen.getByRole("button", { name: "Add line" }).className).toContain("animate-mode-flip");
    expect(localStorage.getItem("spj-invoice-line-mode:u1")).toBe("rows");
  });

  it("opens Dispatch Detail Information from Dispatch, clears the fields, and closes", async () => {
    const u = userEvent.setup();
    show();
    const dispatchButton = await screen.findByRole("button", { name: "Dispatch" });
    await u.hover(dispatchButton);
    expect(await screen.findByRole("heading", { name: "Dispatch Detail Information" })).toBeTruthy();
    expect((screen.getByLabelText("Transporter Type") as HTMLSelectElement).disabled).toBe(true);
    expect((screen.getByLabelText("Driver Name") as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByLabelText("Driver Name") as HTMLInputElement).className).toContain("bg-muted");
    expect((screen.getByLabelText("Driver Name") as HTMLInputElement).className).toContain("opacity-50");
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
    await u.unhover(dispatchButton);
    expect(screen.queryByRole("heading", { name: "Dispatch Detail Information" })).toBeNull();
    await u.click(dispatchButton);
    expect((await screen.findAllByRole("heading", { name: "Dispatch Detail Information" })).length).toBeGreaterThan(0);
    expect((screen.getByLabelText("Transporter Type") as HTMLSelectElement).value).toBe("");
    expect(screen.getByRole("option", { name: "Select Transporter Type" })).toBeTruthy();
    expect(screen.getByRole("option", { name: "Registered Transporter" })).toBeTruthy();
    expect(screen.getByRole("option", { name: "Unregistered Transporter" })).toBeTruthy();
    expect(screen.getByRole("option", { name: "Party Self Transporter" })).toBeTruthy();
    expect(screen.getByLabelText("Transporter Name")).toBeTruthy();
    expect(screen.getByPlaceholderText("Enter Mobile No")).toBeTruthy();
    expect(screen.queryByLabelText("Registered Truck")).toBeNull();
    expect(screen.getByLabelText("Truck No / Vehicle No text entry").getAttribute("data-state")).toBe("unchecked");
    expect(screen.getByText("Truck No / Vehicle No")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Clear" }).querySelector("svg")).toBeNull();
    expect(screen.getByPlaceholderText("Search Truck / Vehicle")).toBeTruthy();
    expect(screen.queryByPlaceholderText("Enter Truck Number")).toBeNull();
    expect(screen.getByPlaceholderText("Enter Driver Name")).toBeTruthy();
    expect(screen.getByPlaceholderText("Enter Driver Mobile No")).toBeTruthy();
    expect(screen.getByPlaceholderText("Enter Receiver Name")).toBeTruthy();
    expect(screen.getByPlaceholderText("Enter Receiver Mobile No")).toBeTruthy();
    expect(screen.getByPlaceholderText("Enter Remark")).toBeTruthy();
    expect(screen.queryByText("Off")).toBeNull();
    expect(screen.queryByText("On")).toBeNull();
    await u.click(screen.getByPlaceholderText("Search Truck / Vehicle"));
    expect(await screen.findByRole("option", { name: "MH12AB1234" })).toBeTruthy();
    await u.keyboard("{Enter}");
    expect((screen.getByLabelText("Truck No / Vehicle No") as HTMLInputElement).value).toBe("MH12AB1234");
    await u.click(screen.getByLabelText("Truck No / Vehicle No text entry"));
    expect(screen.getByPlaceholderText("Enter Truck Number")).toBeTruthy();
    await u.type(screen.getByLabelText("Truck No / Vehicle No"), "MH14XY9999");
    await u.type(screen.getByLabelText("Driver Name"), "Ramesh");
    await u.type(screen.getByLabelText("Remark"), "Gate note");
    expect(screen.getByRole("button", { name: "Save" })).toBeTruthy();
    await u.click(screen.getByRole("button", { name: "Clear" }));
    expect((screen.getByLabelText("Truck No / Vehicle No") as HTMLInputElement).value).toBe("");
    expect((screen.getByLabelText("Driver Name") as HTMLInputElement).value).toBe("");
    expect((screen.getByLabelText("Remark") as HTMLInputElement).value).toBe("");
    await u.click(screen.getByLabelText("Truck No / Vehicle No text entry"));
    await u.type(screen.getByLabelText("Truck No / Vehicle No"), "MH14XY9999");
    await u.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.queryByRole("heading", { name: "Dispatch Detail Information" })).toBeNull();
    await u.click(screen.getByRole("button", { name: "Dispatch" }));
    expect((await screen.findByLabelText("Truck No / Vehicle No") as HTMLInputElement).value).toBe("MH14XY9999");
    await u.click(screen.getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("heading", { name: "Dispatch Detail Information" })).toBeNull();
    expect(screen.queryByLabelText("Truck No / Vehicle No")).toBeNull();
  });
});
