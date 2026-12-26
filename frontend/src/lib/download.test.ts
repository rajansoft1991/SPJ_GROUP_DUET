import { afterEach, expect, it, vi } from "vitest";
import { downloadFile } from "./documents";

afterEach(async () => {
  vi.unstubAllGlobals();
  await new Promise((r) => setTimeout(r, 5));
});

function blobResponse(name = "sales.csv") {
  return {
    ok: true,
    status: 200,
    headers: { get: () => `attachment; filename="${name}"` },
    blob: async () => new Blob(["a,b"]),
  };
}

function fail(status: number, code = "error") {
  return {
    ok: false,
    status,
    json: async () => ({ error: { code, message: "refused" } }),
  };
}

function trackDownload() {
  const created: string[] = [];
  const clicks: string[] = [];
  vi.stubGlobal("URL", {
    createObjectURL: () => {
      created.push("blob");
      return "blob:file";
    },
    revokeObjectURL: () => {},
  });
  const click = vi
    .spyOn(HTMLAnchorElement.prototype, "click")
    .mockImplementation(function (this: HTMLAnchorElement) {
      clicks.push(this.download);
    });
  return { created, clicks, click };
}

it("refreshes the session once and retries a file download", async () => {
  const send = vi
    .fn()
    .mockResolvedValueOnce(fail(401))
    .mockResolvedValueOnce({ ok: true, status: 200 })
    .mockResolvedValueOnce(blobResponse());
  vi.stubGlobal("fetch", send);
  const track = trackDownload();
  await downloadFile("/c/firm/sales/invoices/export", "branch-1");
  expect(send.mock.calls.map((c) => c[0])).toEqual([
    "/api/v1/c/firm/sales/invoices/export",
    "/api/v1/auth/refresh",
    "/api/v1/c/firm/sales/invoices/export",
  ]);
  expect(send.mock.calls[0][1].headers["X-Branch-ID"]).toBe("branch-1");
  expect(send.mock.calls[2][1].headers["X-Branch-ID"]).toBe("branch-1");
  expect(track.created).toEqual(["blob"]);
  expect(track.clicks).toEqual(["sales.csv"]);
});

it("does not download when refresh is refused", async () => {
  const send = vi
    .fn()
    .mockResolvedValueOnce(fail(401, "session_ended"))
    .mockResolvedValueOnce({ ok: false, status: 401, json: async () => ({}) });
  vi.stubGlobal("fetch", send);
  const track = trackDownload();
  await expect(
    downloadFile("/c/firm/sales/invoices/export", "branch-1"),
  ).rejects.toThrow(/download failed|session|refused/i);
  expect(send.mock.calls.map((c) => c[0])).toEqual([
    "/api/v1/c/firm/sales/invoices/export",
    "/api/v1/auth/refresh",
  ]);
  expect(track.created).toEqual([]);
  expect(track.clicks).toEqual([]);
});

it("does not loop when the retried download is still unauthorized", async () => {
  const send = vi
    .fn()
    .mockResolvedValueOnce(fail(401))
    .mockResolvedValueOnce({ ok: true, status: 200 })
    .mockResolvedValueOnce(fail(401, "session_ended"));
  vi.stubGlobal("fetch", send);
  const track = trackDownload();
  await expect(
    downloadFile("/c/firm/sales/invoices/export", null),
  ).rejects.toThrow();
  expect(send.mock.calls.map((c) => c[0])).toEqual([
    "/api/v1/c/firm/sales/invoices/export",
    "/api/v1/auth/refresh",
    "/api/v1/c/firm/sales/invoices/export",
  ]);
  expect(track.created).toEqual([]);
});

it("does not refresh or download a revoked 403", async () => {
  const send = vi.fn().mockResolvedValueOnce(fail(403, "forbidden"));
  vi.stubGlobal("fetch", send);
  const track = trackDownload();
  await expect(
    downloadFile("/c/firm/sales/invoices/export", "branch-1"),
  ).rejects.toThrow();
  expect(send.mock.calls.map((c) => c[0])).toEqual([
    "/api/v1/c/firm/sales/invoices/export",
  ]);
  expect(track.created).toEqual([]);
  expect(track.clicks).toEqual([]);
});

it("shares one refresh across simultaneous unauthorized downloads and keeps each scope", async () => {
  let refreshCalls = 0;
  const send = vi.fn(async (url: string, init?: RequestInit) => {
    if (url === "/api/v1/auth/refresh") {
      refreshCalls += 1;
      return { ok: true, status: 200 };
    }
    const headers = (init?.headers ?? {}) as Record<string, string>;
    if (!(send.mock.calls.filter((c) => c[0] === url).length > 1))
      return fail(401);
    return {
      ...blobResponse(headers["X-Branch-ID"] + ".csv"),
      headers: {
        get: () => `attachment; filename="${headers["X-Branch-ID"]}.csv"`,
      },
    };
  });
  vi.stubGlobal("fetch", send);
  const track = trackDownload();
  await Promise.all([
    downloadFile("/c/firm/sales/invoices/export", "branch-a"),
    downloadFile("/c/firm/inventory/stock/export", "branch-b"),
  ]);
  expect(refreshCalls).toBe(1);
  expect(track.created).toHaveLength(2);
  const retries = send.mock.calls.filter(
    (c) =>
      String(c[0]).includes("/export") &&
      send.mock.calls.filter((x) => x[0] === c[0]).length > 1,
  );
  expect(
    retries.some(
      (c) =>
        ((c[1] as RequestInit).headers as Record<string, string>)[
          "X-Branch-ID"
        ] === "branch-a",
    ),
  ).toBe(true);
  expect(
    retries.some(
      (c) =>
        ((c[1] as RequestInit).headers as Record<string, string>)[
          "X-Branch-ID"
        ] === "branch-b",
    ),
  ).toBe(true);
});
