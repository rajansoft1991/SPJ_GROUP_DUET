/** Split apply skip counts. Older summaries only stored the combined skippedConflict. */
export type AppliedSkip = {
  skippedConflict: number;
  skippedConflicts?: number;
  skippedReview?: number;
};

export function appliedSkipCounts(applied: AppliedSkip, review: number): { conflicts: number; review: number } {
  if (applied.skippedConflicts != null || applied.skippedReview != null) {
    return { conflicts: applied.skippedConflicts ?? 0, review: applied.skippedReview ?? 0 };
  }
  const combined = applied.skippedConflict ?? 0;
  const skippedReview = Math.min(Math.max(review, 0), combined);
  return { conflicts: combined - skippedReview, review: skippedReview };
}
