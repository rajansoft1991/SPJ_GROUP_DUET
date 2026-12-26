"use client";

import {
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";

/**
 * Forms with unsaved work register here, so that changing the working context asks first instead
 * of dropping the work, and closing or reloading the tab warns. Each tab has its own registry.
 *
 * A form registers as "stable" when it survives a change of working branch or line of business
 * in the same company (it keeps its own branch and does not unmount): such a change then goes
 * ahead without asking. Changing the company always leaves the page, so it asks for every form.
 */
const dirty = new Map<string, { stable: boolean }>();

// A session that has ended cannot be kept open by cancelling the browser's
// leave prompt. Ordinary context changes still go through confirmLeave.
export function discardEndedSession() {
  dirty.clear();
  window.removeEventListener("beforeunload", onBeforeUnload);
}

function onBeforeUnload(e: BeforeUnloadEvent) {
  if (dirty.size) {
    e.preventDefault();
    e.returnValue = "";
  }
}

/**
 * Marks the calling form as having unsaved work while `isDirty` is true. `stable`: the form keeps
 * its work through a same-company change of working branch or type (see above); false by default,
 * so a form that has not been checked for this is protected by a question.
 */
export function useUnsavedChanges(isDirty: boolean, stable = false) {
  const id = useId();
  useEffect(() => {
    if (!isDirty) return;
    dirty.set(id, { stable });
    if (dirty.size === 1)
      window.addEventListener("beforeunload", onBeforeUnload);
    return () => {
      dirty.delete(id);
      if (dirty.size === 0)
        window.removeEventListener("beforeunload", onBeforeUnload);
    };
  }, [id, isDirty, stable]);
}

/**
 * Unsaved work measured by what would be saved, not by which events happened. `snapshot` is what
 * the form would send (its request body, without row keys or the version): the form is dirty while
 * it differs from what it was before the user's first touch. So adding a line and removing it again,
 * or retyping the old text, leaves nothing unsaved; a change made only by pressing a button or
 * picking from a list counts; a search typed into a picker does not, because it changes nothing
 * that would be saved. An existing draft compares with the draft as loaded.
 *
 * The baseline is taken at the first touch (not at mount) so that values a form fills in by itself
 * while loading are not mistaken for the user's work. Spread `formProps` on the <form>: events
 * from popovers and dialogs reach it through React portals. `saved` (the save succeeded) clears it.
 */
export function useTrackedChanges(snapshot: unknown, saved = false) {
  const current = JSON.stringify(snapshot);
  const rendered = useRef(current);
  useLayoutEffect(() => {
    rendered.current = current;
  });
  const [baseline, setBaseline] = useState<string | null>(null);
  const touch = useCallback(() => {
    const before = rendered.current; // the state on screen when the user acted, before this change
    setBaseline((b) => b ?? before);
  }, []);
  const isDirty = baseline !== null && baseline !== current && !saved;
  useUnsavedChanges(isDirty, true);
  return {
    dirty: isDirty,
    formProps: {
      onPointerDownCapture: touch,
      onClickCapture: touch,
      onKeyDownCapture: touch,
      onInputCapture: touch,
      onChangeCapture: touch,
    },
  };
}

export function hasUnsavedChanges() {
  return dirty.size > 0;
}

/** True when a form with unsaved work would be dropped by a same-company change of context. */
export function wouldDiscardOnSwitch() {
  return [...dirty.values()].some((d) => !d.stable);
}

/** Asks before a change that would leave unsaved work; true when it may go ahead. */
export function confirmLeave(
  what = "Changing the company, branch or line of business",
) {
  if (!dirty.size) return true;
  return window.confirm(
    `${what} will leave the form you are filling in, and its unsaved changes will be lost. Continue?`,
  );
}

/**
 * Asks before a same-company change of working branch or line of business, only when a form with
 * unsaved work would not survive it. Entry forms keep their own branch, so they are not asked about.
 */
export function confirmSwitch() {
  if (!wouldDiscardOnSwitch()) return true;
  return window.confirm(
    "Changing the branch or line of business will close the form you are filling in, and its unsaved changes will be lost. Continue?",
  );
}
