import { describe, expect, it } from "vitest";
import { refundDue } from "./pos";

const n = (v: number) => BigInt(v);

describe("refundDue", () => {
  it("rounds the cumulative entitlement so ten single returns pay back the sale", () => {
    let priorLines = n(0);
    let priorRefunds = n(0);
    const want = [300, 200, 300, 200, 300, 200, 300, 200, 300, 200].map(n);
    for (let i = 0; i < want.length; i++) {
      const got = refundDue(
        priorLines,
        n(250),
        priorRefunds,
        n(2500),
        i === want.length - 1,
      );
      expect(got).toBe(want[i]);
      expect(got >= n(0)).toBe(true);
      priorLines += n(250);
      priorRefunds += got;
    }
    expect(priorRefunds).toBe(n(2500));
  });

  it("reports a negative remainder when the sale was already over-refunded", () => {
    expect(refundDue(n(2250), n(250), n(2700), n(2500), true) < n(0)).toBe(
      true,
    );
  });
});
