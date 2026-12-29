import { describe, expect, it } from "vitest";
import { altFromBase, baseFromAlt } from "./alt-unit";

describe("alternate unit quantity", () => {
  it("fills the other quantity exactly", () => {
    expect(baseFromAlt("2", "50")).toBe("100");
    expect(altFromBase("100", "50")).toBe("2");
    expect(baseFromAlt("1", "0.5")).toBe("0.5");
    expect(altFromBase("0.5", "0.5")).toBe("1");
  });

  it("refuses a quantity that does not fit 3 decimals", () => {
    expect(altFromBase("1", "3")).toBeNull();
    expect(baseFromAlt("0", "50")).toBeNull();
  });
});
