"use client";

import { useEffect, useId, useState } from "react";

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

/**
 * For editors without their own change tracking (journals, payments, stock documents, notes,
 * goods receipts): marks the form dirty once the user types, picks or presses anything inside it,
 * pickers in popovers included (React events reach the form through portals). Spread the props
 * on the <form>. Saving usually leaves the page; call `clean` when it does not.
 */
export function useDirtyForm(saved = false) {
  const [dirty, setDirty] = useState(false);
  useUnsavedChanges(dirty && !saved);
  const mark = () => setDirty(true);
  const onClickCapture = (e: React.MouseEvent) => {
    const b = (e.target as HTMLElement).closest("button");
    if (b && b.type !== "submit") mark(); // add or remove a line, a picker choice
  };
  return { dirty, clean: () => setDirty(false), formProps: { onChangeCapture: mark, onClickCapture } };
}

export function hasUnsavedChanges() {
  return dirty.size > 0;
}

/** Asks before a change that would leave unsaved work; true when it may go ahead. */
export function confirmLeave(what = "Changing the company, branch or line of business") {
  if (!dirty.size) return true;
  return window.confirm(`${what} will leave the form you are filling in, and its unsaved changes will be lost. Continue?`);
}
