/** T33: Card and Table keep the same filters and the same records. */
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { RegisterCards, RegisterLayoutSwitch, useRegisterLayout } from "./register-view";

const replace = vi.fn();
let search = "q=acme&status=posted";

vi.mock("next/navigation", () => ({
  usePathname: () => "/c/co/purchase/bills",
  useRouter: () => ({ replace }),
  useSearchParams: () => new URLSearchParams(search),
}));

function LayoutProbe() {
  return <p>layout:{useRegisterLayout()}</p>;
}

describe("T33 register Card/Table", () => {
  it("keeps the current filters when the view changes", async () => {
    search = "q=acme&status=posted";
    render(
      <>
        <LayoutProbe />
        <RegisterLayoutSwitch />
      </>,
    );
    expect(screen.getByText("layout:table")).toBeTruthy();
    await userEvent.click(screen.getByRole("radio", { name: "Card" }));
    expect(replace).toHaveBeenCalledWith("/c/co/purchase/bills?q=acme&status=posted&view=card", { scroll: false });
  });

  it("shows the same record ids in Card view", () => {
    render(
      <RegisterCards
        items={[
          { id: "b1", href: "/b1", title: "Draft", subtitle: "Acme" },
          { id: "b2", href: "/b2", title: "HO/PB/1", subtitle: "Beta" },
        ]}
      />,
    );
    expect([...document.querySelectorAll("[data-register-id]")].map((n) => n.getAttribute("data-register-id"))).toEqual(["b1", "b2"]);
  });
});
