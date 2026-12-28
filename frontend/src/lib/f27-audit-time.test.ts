import { describe, expect, it } from "vitest";
import { formatDateTime, formatIST } from "./utils";

// B05 F27: audit times show in Indian Standard Time whatever the browser's own zone.
describe("formatIST", () => {
  it("shows a UTC moment as IST, 5 h 30 min ahead", () => {
    const s = formatIST("2026-12-17T19:45:00Z");
    expect(s.endsWith(" IST")).toBe(true);
    expect(s).toMatch(/18 Dec 2026/);
    expect(s).toMatch(/1:15/);
  });
  it("shows a dash for no time", () => {
    expect(formatIST(null)).toBe("—");
  });
  it("shows screen date-times in IST", () => {
    const s = formatDateTime("2026-12-17T19:45:00Z");
    expect(s.endsWith(" IST")).toBe(true);
    expect(s).toMatch(/18 Dec 2026/);
    expect(s).toMatch(/1:15/);
  });
});
