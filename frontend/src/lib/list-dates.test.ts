import { describe, expect, it } from "vitest";
import { LIST_DATE_PRESETS, resolveListDates, todayIST } from "./list-dates";

describe("F61 list dates", () => {
  it("keeps twelve choices and defaults to Current Quarter", () => {
    expect(LIST_DATE_PRESETS).toHaveLength(12);
    const d = resolveListDates({}, new Date("2026-12-24T10:00:00Z"));
    expect(d.preset).toBe("current_quarter");
    expect(d.from).toBe("2026-10-01");
    expect(d.to).toBe("2026-12-24");
  });

  it("uses India time at midnight IST", () => {
    expect(todayIST(new Date("2026-03-31T18:30:00Z"))).toBe("2026-04-01");
    const d = resolveListDates({}, new Date("2026-03-31T18:30:00Z"));
    expect(d.from).toBe("2026-04-01");
    expect(d.to).toBe("2026-04-01");
  });

  it("keeps 29 February in a leap previous year", () => {
    const d = resolveListDates({ range: "previous_year" }, new Date("2024-05-01T06:00:00Z"));
    expect(d.from).toBe("2023-04-01");
    expect(d.to).toBe("2024-03-31");
    const leap = resolveListDates({ range: "q4" }, new Date("2024-02-29T06:00:00Z"));
    expect(leap.from).toBe("2024-01-01");
    expect(leap.to).toBe("2024-02-29");
  });

  it("lets All Dates drop only the date filter", () => {
    const d = resolveListDates({ range: "all" }, new Date("2026-12-24T10:00:00Z"));
    expect(d.from).toBe("");
    expect(d.to).toBe("");
  });

  it("keeps a custom future due date", () => {
    const d = resolveListDates({ range: "custom", from: "2026-12-01", to: "2027-01-15" });
    expect(d.to).toBe("2027-01-15");
  });
});

describe("Date Reset (Duet D2.6)", () => {
  it("goes to the current financial year first, then back to the current quarter", async () => {
    const { dateReset } = await import("./list-dates");
    expect(dateReset("current_quarter")).toBe("current_year");
    expect(dateReset("current_year")).toBe("current_quarter");
    expect(dateReset("all")).toBe("current_year");
  });
});
