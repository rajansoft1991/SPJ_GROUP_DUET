import { afterEach, expect, it, vi } from "vitest";
import { announceSessionChange, watchSessionChange } from "./session-change";

afterEach(() => {
  vi.unstubAllGlobals();
});

it("forgets an old tab on a user change and does not loop on its own login or unrelated settings", () => {
  vi.stubGlobal("BroadcastChannel", undefined);
  const clear = vi.fn();
  const stop = watchSessionChange(clear);
  try {
    announceSessionChange();
    const key = "spj-session-change";
    expect(localStorage.getItem(key)).toMatch(/^[0-9a-f]{32}$/);
    window.dispatchEvent(new StorageEvent("storage", { key: "theme" }));
    window.dispatchEvent(new Event("focus"));
    expect(clear).not.toHaveBeenCalled();
    localStorage.setItem(key, "different-session");
    window.dispatchEvent(new StorageEvent("storage", { key }));
    window.dispatchEvent(new Event("focus"));
    expect(clear).toHaveBeenCalledTimes(1);
  } finally {
    stop();
  }
});

it("checks a frozen tab even if it missed sign-out and the following login", () => {
  const clear = vi.fn();
  const stop = watchSessionChange(clear);
  try {
    localStorage.setItem("spj-session-change", "replacement");
    window.dispatchEvent(
      new PageTransitionEvent("pageshow", { persisted: true }),
    );
    expect(clear).toHaveBeenCalledTimes(1);
  } finally {
    stop();
  }
});

it("invalidates a peer through messaging when storage writes failed", () => {
  const peer = {
    close: vi.fn(),
    onmessage: null as null | ((e: MessageEvent) => void),
  };
  vi.stubGlobal(
    "BroadcastChannel",
    class {
      constructor() {
        return peer;
      }
    },
  );
  const clear = vi.fn();
  const stop = watchSessionChange(clear);
  try {
    peer.onmessage?.(new MessageEvent("message", { data: null }));
    expect(clear).toHaveBeenCalledOnce();
  } finally {
    stop();
  }
  expect(peer.close).toHaveBeenCalledOnce();
});

it("unsubscribes when the provider unmounts", () => {
  const clear = vi.fn();
  watchSessionChange(clear)();
  localStorage.setItem("spj-session-change", "later");
  document.dispatchEvent(new Event("visibilitychange"));
  expect(clear).not.toHaveBeenCalled();
});
