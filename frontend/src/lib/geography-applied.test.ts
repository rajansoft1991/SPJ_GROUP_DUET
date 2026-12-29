import { describe, expect, it } from "vitest";
import { appliedSkipCounts } from "./geography-applied";

describe("appliedSkipCounts", () => {
  it("shows the separate counts from a new summary", () => {
    expect(appliedSkipCounts({ skippedConflict: 22809, skippedConflicts: 0, skippedReview: 22809 }, 22809)).toEqual({
      conflicts: 0,
      review: 22809,
    });
    expect(appliedSkipCounts({ skippedConflict: 5, skippedConflicts: 4, skippedReview: 1 }, 1)).toEqual({ conflicts: 4, review: 1 });
  });

  it("splits an older combined summary using the review count", () => {
    expect(appliedSkipCounts({ skippedConflict: 22809 }, 22809)).toEqual({ conflicts: 0, review: 22809 });
    expect(appliedSkipCounts({ skippedConflict: 5 }, 1)).toEqual({ conflicts: 4, review: 1 });
  });
});
