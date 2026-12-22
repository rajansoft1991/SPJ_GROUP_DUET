/**
 * A fake API for component tests: answers GETs from fixtures and records every request, so a test
 * can assert that nothing was sent (or exactly what was). Synthetic data only.
 */
import { vi } from "vitest";

export type Call = { method: string; path: string; body: unknown; branch: string | null; key: string | null };
type Reply = unknown | ((call: Call) => unknown);
type Route = { method: string; path: RegExp; status?: number; reply: Reply };

export function installServer() {
  const routes: Route[] = [];
  const calls: Call[] = [];
  let fallback: Reply | undefined;
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === "string" ? input : input.toString();
    const path = url.replace(/^\/api\/v1/, "");
    const method = (init?.method ?? "GET").toUpperCase();
    const headers = (init?.headers ?? {}) as Record<string, string>;
    const call: Call = { method, path, body: init?.body ? JSON.parse(String(init.body)) : undefined, branch: headers["X-Branch-ID"] ?? null, key: headers["Idempotency-Key"] ?? null };
    calls.push(call);
    const r = routes.find((x) => x.method === method && x.path.test(path)) ?? (method === "GET" && fallback !== undefined ? { method, path: /./, reply: fallback } : undefined);
    if (!r) return new Response(JSON.stringify({ error: { code: "not_found", message: "Not found in test server." } }), { status: 404 });
    // A reply function may return a promise, to hold the answer back while a test acts on the form.
    const data = await (typeof r.reply === "function" ? (r.reply as (c: Call) => unknown)(call) : r.reply);
    return new Response(JSON.stringify(data ?? {}), { status: r.status ?? 200, headers: { "Content-Type": "application/json" } });
  });
  globalThis.fetch = fetchMock as unknown as typeof fetch;
  return {
    calls,
    on(method: string, path: RegExp, reply: Reply, status?: number) {
      routes.push({ method, path, reply, status });
    },
    /** Replaces the answer to a route from now on, as when the server's data changes (a refetch then sees it). */
    replace(method: string, path: RegExp, reply: Reply, status?: number) {
      routes.unshift({ method, path, reply, status });
    },
    /** The answer to any other GET (lists and lookups). */
    otherwise(reply: Reply) {
      fallback = reply;
    },
    /** Requests that would change something on the server. */
    mutations: () => calls.filter((c) => c.method !== "GET"),
  };
}
