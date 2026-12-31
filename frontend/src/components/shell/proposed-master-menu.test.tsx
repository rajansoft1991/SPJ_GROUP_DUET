import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { PROPOSED_MASTER_MENU, proposedMenuLeaves } from "@/lib/proposed-master-menu";
import { ProposedMasterMenu } from "./proposed-master-menu";

describe("Proposed Master Menu", () => {
  it("keeps the nine review groups and every final child without a link", async () => {
    const user = userEvent.setup();
    render(
      <nav aria-label="Proposed Master Menu">
        <ProposedMasterMenu />
      </nav>,
    );

    expect(PROPOSED_MASTER_MENU.children?.map((g) => g.title)).toEqual([
      "Administration & System Settings",
      "Common Masters",
      "Shared Logistics Masters",
      "Petroleum Masters",
      "Distribution Masters",
      "H&T Masters",
      "Warehousing Masters",
      "Opening & Verification",
      "Master Audit",
    ]);
    expect(proposedMenuLeaves()).toHaveLength(155);

    const nav = screen.getByRole("navigation", { name: "Proposed Master Menu" });
    expect(within(nav).queryByRole("link")).toBeNull();

    await user.click(within(nav).getByRole("button", { name: "Proposed Master Menu" }));
    await user.click(within(nav).getByRole("button", { name: "Administration & System Settings" }));
    await user.click(within(nav).getByRole("button", { name: "Organization Structure" }));
    expect(within(nav).getByText("Group of Companies")).toBeTruthy();
    expect(within(nav).queryByRole("link", { name: "Group of Companies" })).toBeNull();

    await user.click(within(nav).getByRole("button", { name: "Organization Structure" }));
    expect(within(nav).queryByText("Group of Companies")).toBeNull();
  });
});
