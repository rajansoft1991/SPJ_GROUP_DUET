import { describe, expect, it, vi } from "vitest";
import { formatDate, today } from "./shared";

describe("Indian business dates", () => {
  it("keeps 1 April on the same calendar day", () => {
    expect(formatDate("2026-04-01")).toBe("1 Apr 2026");
  });

  it("uses the India date for today", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-03-31T20:00:00Z")); // 1 Apr 2026, 01:30 IST
    expect(today()).toBe("2026-04-01");
    vi.useRealTimers();
  });
});
