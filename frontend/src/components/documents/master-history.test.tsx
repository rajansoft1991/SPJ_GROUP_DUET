/** T11 / T34: a name change is shown once, even when the audit row also keeps previousName. */
import { describe, expect, it } from "vitest";
import { changeText } from "./master-history";

describe("changeText", () => {
  it("shows a customer name change once when previousName is also stored", () => {
    expect(
      changeText({
        customer: "Bengaluru Retail Hub UAT",
        previousName: "Bengaluru Retail Hub",
        name: { from: "Bengaluru Retail Hub", to: "Bengaluru Retail Hub UAT" },
      }),
    ).toBe("name: Bengaluru Retail Hub → Bengaluru Retail Hub UAT");
  });

  it("still shows an older row that only has previousName", () => {
    expect(changeText({ customer: "Renamed customer", previousName: "Synthetic customer" })).toBe(
      "name: Synthetic customer → Renamed customer",
    );
  });
});
