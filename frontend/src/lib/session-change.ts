// Cookies are shared by tabs. Cached queries and unfinished forms are not.
// Only publish a random change marker, never user data, tokens or company IDs.
const key = "spj-session-change";
let current: string | null | undefined;

function marker() {
  try {
    return localStorage.getItem(key);
  } catch {
    return undefined;
  }
}

export function announceSessionChange() {
  const value = Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) =>
    b.toString(16).padStart(2, "0"),
  ).join("");
  current = value;
  try {
    localStorage.setItem(key, value);
  } catch {
    current = undefined;
  }
  // Browsers can allow same-origin messaging but disable persistent storage.
  try {
    const channel = new BroadcastChannel(key);
    channel.postMessage(current ?? null);
    channel.close();
  } catch {
    // The storage event works independently of BroadcastChannel.
  }
}

export function watchSessionChange(onChange: () => void) {
  current = marker();
  let closed = false;
  const changed = () => {
    if (closed) return;
    closed = true;
    onChange();
  };
  const check = () => {
    if (current !== marker()) changed();
  };
  const storage = (e: StorageEvent) => {
    if (e.key === key || e.key === null) check();
  };
  const restored = (event: PageTransitionEvent) => {
    // A frozen tab can miss messages. Never trust a restored page when
    // there's no persistent marker to check against.
    if (event.persisted && current === undefined) changed();
    else check();
  };
  let channel: BroadcastChannel | undefined;
  try {
    channel = new BroadcastChannel(key);
    channel.onmessage = (event) => {
      if (current === undefined || event.data === null) changed();
      else if (event.data !== current) check();
    };
  } catch {
    // Some browsers only provide storage events.
  }
  window.addEventListener("storage", storage);
  window.addEventListener("pageshow", restored);
  window.addEventListener("focus", check);
  document.addEventListener("visibilitychange", check);
  return () => {
    closed = true;
    channel?.close();
    window.removeEventListener("storage", storage);
    window.removeEventListener("pageshow", restored);
    window.removeEventListener("focus", check);
    document.removeEventListener("visibilitychange", check);
  };
}
