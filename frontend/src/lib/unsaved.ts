"use client";

import { useEffect, useId } from "react";

/**
 * Forms with unsaved work register here, so that changing the working context (company, branch
 * or line of business) asks first instead of dropping the work, and closing or reloading the tab
 * warns. Each tab has its own registry.
 */
const dirty = new Set<string>();

function onBeforeUnload(e: BeforeUnloadEvent) {
  if (dirty.size) {
    e.preventDefault();
    e.returnValue = "";
  }
}

/** Marks the calling form as having unsaved work while `isDirty` is true. */
export function useUnsavedChanges(isDirty: boolean) {
  const id = useId();
  useEffect(() => {
    if (!isDirty) return;
    dirty.add(id);
    if (dirty.size === 1) window.addEventListener("beforeunload", onBeforeUnload);
    return () => {
      dirty.delete(id);
      if (dirty.size === 0) window.removeEventListener("beforeunload", onBeforeUnload);
    };
  }, [id, isDirty]);
}

export function hasUnsavedChanges() {
  return dirty.size > 0;
}

/** Asks before a change that would leave unsaved work; true when it may go ahead. */
export function confirmLeave(what = "Changing the company, branch or line of business") {
  if (!dirty.size) return true;
  return window.confirm(`${what} will leave the form you are filling in, and its unsaved changes will be lost. Continue?`);
}
