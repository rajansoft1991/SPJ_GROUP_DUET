"use client";

import { useState } from "react";

export const REQUEST_IDENTITY_ERROR =
  "This entry could not get a safe request identity. What you typed is still here. Try again before saving.";

/** One UUID for this entry. Throws when the browser cannot make a safe identity. */
export function makeRequestIdentity(): string {
  const make = globalThis.crypto?.randomUUID;
  if (typeof make !== "function") {
    throw new Error(REQUEST_IDENTITY_ERROR);
  }
  try {
    const key = make.call(globalThis.crypto);
    if (!key) throw new Error(REQUEST_IDENTITY_ERROR);
    return key;
  } catch {
    throw new Error(REQUEST_IDENTITY_ERROR);
  }
}

/** Keeps one identity for the life of the form. A failed generation blocks saving until a retry works. */
export function useRequestIdentity() {
  const [state, setState] = useState(() => {
    try {
      return { key: makeRequestIdentity(), error: "" };
    } catch {
      return { key: "", error: REQUEST_IDENTITY_ERROR };
    }
  });
  const retry = () => {
    try {
      setState({ key: makeRequestIdentity(), error: "" });
    } catch {
      setState({ key: "", error: REQUEST_IDENTITY_ERROR });
    }
  };
  return { key: state.key, error: state.error, ready: state.key !== "", retry };
}

/** A new document must not be written without the identity made for this entry. */
export function assertRequestIdentity(creating: boolean, key: string) {
  if (creating && !key) throw new Error(REQUEST_IDENTITY_ERROR);
}
