import { afterEach, expect, it, vi } from "vitest";
import { downloadBackup, uploadBackup } from "./backup";

afterEach(async () => {
  vi.unstubAllGlobals();
  await new Promise((r) => setTimeout(r, 5));
});

function trackDownload() {
  const created: string[] = [];
  const clicks: string[] = [];
  vi.stubGlobal("URL", {
    createObjectURL: () => {
      created.push("blob");
      return "blob:backup";
    },
    revokeObjectURL: () => {},
  });
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (
    this: HTMLAnchorElement,
  ) {
    clicks.push(this.download);
  });
  return { created, clicks };
}

it("keeps the local backup filename out of the request URL", async () => {
  const send = vi
    .fn()
    .mockResolvedValue({
      ok: true,
      json: async () => ({ name: "uploaded-1.dump" }),
    });
  vi.stubGlobal("fetch", send);
  const file = new File(["PGDMP"], "private-customer.dump");
  await uploadBackup("firm", file);
  expect(send).toHaveBeenCalledWith(
    "/api/v1/c/firm/admin/backups/upload?filename=backup.dump",
    expect.objectContaining({
      body: file,
      credentials: "same-origin",
      cache: "no-store",
    }),
  );
});

it("refreshes the session once when a backup download is unauthorized", async () => {
  const send = vi
    .fn()
    .mockResolvedValueOnce({ ok: false, status: 401, json: async () => ({}) })
    .mockResolvedValueOnce({ ok: true, status: 200 })
    .mockResolvedValueOnce({
      ok: true,
      status: 200,
      blob: async () => new Blob(["dump"]),
    });
  vi.stubGlobal("fetch", send);
  const track = trackDownload();
  await downloadBackup("firm", "daily.dump");
  expect(send.mock.calls.map((c) => c[0])).toEqual([
    "/api/v1/c/firm/admin/backups/daily.dump/download",
    "/api/v1/auth/refresh",
    "/api/v1/c/firm/admin/backups/daily.dump/download",
  ]);
  expect(track.created).toEqual(["blob"]);
  expect(track.clicks).toEqual(["daily.dump"]);
});

it("does not download a backup when refresh is refused", async () => {
  const send = vi
    .fn()
    .mockResolvedValueOnce({
      ok: false,
      status: 401,
      json: async () => ({
        error: { code: "session_ended", message: "ended" },
      }),
    })
    .mockResolvedValueOnce({
      ok: false,
      status: 401,
      json: async () => ({
        error: { code: "session_ended", message: "ended" },
      }),
    });
  vi.stubGlobal("fetch", send);
  const track = trackDownload();
  await expect(downloadBackup("firm", "daily.dump")).rejects.toThrow();
  expect(send.mock.calls.map((c) => c[0])).toEqual([
    "/api/v1/c/firm/admin/backups/daily.dump/download",
    "/api/v1/auth/refresh",
  ]);
  expect(track.created).toEqual([]);
  expect(track.clicks).toEqual([]);
});

it("does not loop when the retried backup download is still unauthorized", async () => {
  const send = vi
    .fn()
    .mockResolvedValueOnce({ ok: false, status: 401, json: async () => ({}) })
    .mockResolvedValueOnce({ ok: true, status: 200 })
    .mockResolvedValueOnce({
      ok: false,
      status: 401,
      json: async () => ({
        error: { code: "session_ended", message: "ended" },
      }),
    });
  vi.stubGlobal("fetch", send);
  const track = trackDownload();
  await expect(downloadBackup("firm", "daily.dump")).rejects.toThrow();
  expect(
    send.mock.calls.filter((c) => c[0] === "/api/v1/auth/refresh"),
  ).toHaveLength(1);
  expect(track.created).toEqual([]);
});

it("does not refresh or download a revoked backup 403", async () => {
  const send = vi
    .fn()
    .mockResolvedValueOnce({
      ok: false,
      status: 403,
      json: async () => ({ error: { code: "forbidden", message: "no" } }),
    });
  vi.stubGlobal("fetch", send);
  const track = trackDownload();
  await expect(downloadBackup("firm", "daily.dump")).rejects.toThrow();
  expect(send.mock.calls.map((c) => c[0])).toEqual([
    "/api/v1/c/firm/admin/backups/daily.dump/download",
  ]);
  expect(track.created).toEqual([]);
});

it("shares one refresh across simultaneous unauthorized backup downloads", async () => {
  let refreshCalls = 0;
  const seen = new Map<string, number>();
  const send = vi.fn(async (url: string) => {
    if (url === "/api/v1/auth/refresh") {
      refreshCalls += 1;
      return { ok: true, status: 200 };
    }
    const n = (seen.get(url) ?? 0) + 1;
    seen.set(url, n);
    if (n === 1) return { ok: false, status: 401, json: async () => ({}) };
    return { ok: true, status: 200, blob: async () => new Blob(["dump"]) };
  });
  vi.stubGlobal("fetch", send);
  const track = trackDownload();
  await Promise.all([
    downloadBackup("firm", "daily.dump"),
    downloadBackup("firm", "weekly.dump"),
  ]);
  expect(refreshCalls).toBe(1);
  expect(track.created).toHaveLength(2);
  expect(track.clicks.sort()).toEqual(["daily.dump", "weekly.dump"]);
});

it("refuses the wrong extension and oversized files before transfer", async () => {
  const send = vi.fn();
  vi.stubGlobal("fetch", send);
  await expect(
    uploadBackup("firm", new File(["a"], "wrong.csv")),
  ).rejects.toThrow(/dump/);
  const big = new File([], "large.dump");
  Object.defineProperty(big, "size", { value: 2 ** 31 + 1 });
  await expect(uploadBackup("firm", big)).rejects.toThrow(/2 GiB/);
  expect(send).not.toHaveBeenCalled();
});
