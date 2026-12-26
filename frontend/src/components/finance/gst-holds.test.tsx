/**
 * DUET-FIX 07: documents with no known GST registration are listed above the return and are
 * said to be counted nowhere. Synthetic data only.
 */
import { render, screen, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import type { GSTResponse } from "@/lib/finance";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/navigation", () => ({
  usePathname: () => "/",
  useRouter: () => ({ replace: vi.fn() }),
  useSearchParams: () => new URLSearchParams(),
}));
vi.mock("next/link", () => ({
  default: ({ href, children }: { href: string; children: ReactNode }) => (
    <a href={href}>{children}</a>
  ),
}));

const { Holds } = await import("./gst");

describe("GST holds", () => {
  it("lists each held document with its reason", () => {
    const d = {
      gstin: "20AAAAA0000A1ZG",
      exceptions: [
        {
          kind: "Sales invoice",
          number: "RNA1/2",
          date: "2026-11-10",
          branch: "RNA1",
          reason:
            "Posted before each document recorded its GSTIN, so its registration is not known.",
        },
        {
          kind: "Sales invoice",
          number: "PAT1/1",
          date: "2026-11-10",
          branch: "PAT1",
          reason: "Recorded under 20AAAAA0000A1ZG, but its branch is in Bihar.",
        },
      ],
    } as unknown as GSTResponse;
    render(<Holds data={d} />);
    expect(
      screen.getByText("2 item(s) hold the final return for 20AAAAA0000A1ZG"),
    ).toBeTruthy();
    const list = screen.getByRole("list", {
      name: "Items that hold the final return",
    });
    expect(within(list).getAllByRole("listitem")).toHaveLength(2);
    expect(within(list).getByText(/its branch is in Bihar/)).toBeTruthy();
  });

  it("shows nothing when nothing holds the return", () => {
    const { container } = render(
      <Holds data={{ gstin: "x", exceptions: [] } as unknown as GSTResponse} />,
    );
    expect(container.textContent).toBe("");
  });
});
