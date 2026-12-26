/**
 * COMMON-05 list periods: Current Quarter by default (quarter start to today), presets counted
 * from the company's financial year, nothing ending after today, and "today" in India.
 */
import { describe, expect, it } from "vitest";
import {
  fyChoices,
  fyLabel,
  indiaToday,
  nextReset,
  presetLabel,
  resolvePeriod,
} from "./period";

const today = "2026-12-22"; // April financial year: Q3 runs October to December
const r = (
  period: string,
  extra: Record<string, string> = {},
  fyStart = 4,
  day = today,
) => resolvePeriod({ period, ...extra }, fyStart, day);

describe("resolvePeriod", () => {
  it("defaults to the current quarter, from its first day to today", () => {
    expect(resolvePeriod({}, 4, today)).toMatchObject({
      preset: "quarter",
      from: "2026-10-01",
      to: "2026-12-22",
    });
    expect(r("nonsense")).toMatchObject({ preset: "quarter" });
  });
  it("works out each preset", () => {
    expect(r("month")).toMatchObject({ from: "2026-12-01", to: "2026-12-22" });
    expect(r("prevMonth")).toMatchObject({
      from: "2026-11-01",
      to: "2026-11-30",
    });
    expect(r("prevQuarter")).toMatchObject({
      from: "2026-07-01",
      to: "2026-09-30",
    });
    expect(r("q1")).toMatchObject({
      from: "2026-04-01",
      to: "2026-06-30",
      fy: 2026,
    });
    expect(r("q3")).toMatchObject({ from: "2026-10-01", to: "2026-12-22" });
    expect(r("fy")).toMatchObject({ from: "2026-04-01", to: "2026-12-22" });
    expect(r("prevFy")).toMatchObject({ from: "2025-04-01", to: "2026-03-31" });
    expect(r("all")).toMatchObject({ from: "", to: "" });
  });
  it("refuses a quarter wholly in the future and lets an earlier year's be chosen", () => {
    expect(r("q4").problem).toMatch(/not started/);
    expect(r("q4", { fy: "2025" })).toMatchObject({
      from: "2026-01-01",
      to: "2026-03-31",
      fy: 2025,
    });
    expect(r("q1", { fy: "2030" })).toMatchObject({
      fy: 2026,
      from: "2026-04-01",
    });
  });
  it("never ends a custom range after today, and reads old addresses as custom", () => {
    expect(r("custom", { from: "2026-12-01", to: "2027-01-31" })).toMatchObject(
      { from: "2026-12-01", to: "2026-12-22" },
    );
    expect(
      resolvePeriod({ from: "2026-05-01", to: "2026-05-31" }, 4, today),
    ).toMatchObject({ preset: "custom", from: "2026-05-01", to: "2026-05-31" });
    expect(
      r("custom", { from: "2026-06-01", to: "2026-05-01" }).problem,
    ).toMatch(/after the end/);
  });
  it("on 1 April the current quarter is one day and the previous one is January to March", () => {
    expect(r("quarter", {}, 4, "2027-04-01")).toMatchObject({
      from: "2027-04-01",
      to: "2027-04-01",
    });
    expect(r("prevQuarter", {}, 4, "2027-04-01")).toMatchObject({
      from: "2027-01-01",
      to: "2027-03-31",
    });
    expect(r("q2", {}, 4, "2027-04-01").problem).toBeTruthy();
  });
  it("counts from the company's own financial year start", () => {
    expect(r("quarter", {}, 1)).toMatchObject({ from: "2026-10-01" });
    expect(r("fy", {}, 1)).toMatchObject({
      from: "2026-01-01",
      to: "2026-12-22",
    });
    expect(r("prevFy", {}, 1)).toMatchObject({
      from: "2025-01-01",
      to: "2025-12-31",
    });
    expect(r("q1", {}, 7)).toMatchObject({
      from: "2026-07-01",
      to: "2026-09-30",
    });
    expect(r("prevQuarter", {}, 7, "2026-08-10")).toMatchObject({
      from: "2026-04-01",
      to: "2026-06-30",
    });
  });
});

describe("labels and today", () => {
  it("labels financial years, never calendar years", () => {
    expect(fyLabel(2026, 4)).toBe("2026-27");
    expect(fyLabel(2026, 1)).toBe("2026");
    expect(presetLabel("fy", 4, today)).toBe("Current Financial Year 2026-27");
    expect(presetLabel("prevFy", 4, today)).toBe(
      "Previous Financial Year 2025-26",
    );
    expect(fyChoices(4, today)[0]).toEqual({
      value: 2026,
      label: "Financial Year 2026-27",
    });
  });
  it("reset switches between the financial year and the quarter", () => {
    expect(nextReset("quarter")).toBe("fy");
    expect(nextReset("fy")).toBe("quarter");
    expect(nextReset("custom")).toBe("fy");
  });
  it("takes today in India", () => {
    expect(indiaToday(new Date("2027-03-31T18:31:00Z"))).toBe("2027-04-01");
    expect(indiaToday(new Date("2027-03-31T18:29:00Z"))).toBe("2027-03-31");
  });
});
