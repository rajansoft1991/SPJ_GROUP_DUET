/**
 * DUET-FIX 11: the list columns show exact quantities per unit, never converted, and say "Not
 * changed" for a document nobody edited instead of inventing a name. Synthetic data only.
 */
import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { ChangedCell, formatQty, QtyCell } from "./list-columns";

const table = (ui: React.ReactNode) =>
  render(
    <table>
      <tbody>
        <tr>{ui}</tr>
      </tbody>
    </table>,
  );

describe("list columns", () => {
  it("writes each unit's exact total without trailing zeros", () => {
    expect(
      formatQty([
        { unit: "BOX", qty: "3.000" },
        { unit: "NOS", qty: "1.500" },
      ]),
    ).toBe("3 BOX, 1.5 NOS");
    expect(formatQty([{ unit: "KG", qty: "-0.250" }])).toBe("-0.25 KG");
    expect(formatQty(undefined)).toBe("");
  });

  it("shows one line per unit and nothing for a document without lines", () => {
    const { container } = table(
      <QtyCell
        quantity={[
          { unit: "BAG", qty: "10.000" },
          { unit: "KG", qty: "5.000" },
        ]}
      />,
    );
    expect(screen.getByText("10 BAG")).toBeTruthy();
    expect(screen.getByText("5 KG")).toBeTruthy();
    expect(container.querySelectorAll("td div")).toHaveLength(2);
  });

  it("names the last editor, or says it was not changed", () => {
    table(<ChangedCell by="Synthetic admin" at="2026-12-26T04:00:00Z" />);
    expect(screen.getByText("Synthetic admin")).toBeTruthy();
    table(<ChangedCell by={null} at={null} />);
    expect(screen.getByText("Not changed")).toBeTruthy();
  });

  it("names who created a master that nobody has edited", () => {
    table(<ChangedCell by={null} at={null} createdBy="Synthetic maker" createdAt="2026-12-26T04:00:00Z" />);
    expect(screen.getByText("Synthetic maker")).toBeTruthy();
    expect(screen.getByText(/Created /)).toBeTruthy();
  });
});
