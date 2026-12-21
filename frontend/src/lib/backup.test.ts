import { afterEach, expect, it, vi } from "vitest";
import { downloadBackup, uploadBackup } from "./backup";

afterEach(() => {
  vi.unstubAllGlobals();
});

it("keeps the local backup filename out of the request URL", async () => {
  const send = vi.fn().mockResolvedValue({ ok: true, json: async () => ({ name: "uploaded-1.dump" }) });
  vi.stubGlobal("fetch", send);
  const file = new File(["PGDMP"], "private-customer.dump");
  await uploadBackup("firm", file);
  expect(send).toHaveBeenCalledWith(
    "/api/v1/c/firm/admin/backups/upload?filename=backup.dump",
    expect.objectContaining({ body: file, credentials: "same-origin", cache: "no-store" }),
  );
});

it("refreshes the session once when a backup download is unauthorized", async () => {
  const send = vi.fn()
    .mockResolvedValueOnce({ ok: false, status: 401, json: async () => ({}) })
    .mockResolvedValueOnce({ ok: true, status: 200 })
    .mockResolvedValueOnce({
      ok: true,
      status: 200,
      blob: async () => new Blob(["dump"]),
    });
  vi.stubGlobal("fetch", send);
  vi.stubGlobal("URL", { createObjectURL: () => "blob:backup", revokeObjectURL: () => {} });
  await downloadBackup("firm", "daily.dump");
  expect(send.mock.calls.map((c) => c[0])).toEqual([
    "/api/v1/c/firm/admin/backups/daily.dump/download",
    "/api/v1/auth/refresh",
    "/api/v1/c/firm/admin/backups/daily.dump/download",
  ]);
});

it("refuses the wrong extension and oversized files before transfer", async () => {
  const send = vi.fn();
  vi.stubGlobal("fetch", send);
  await expect(uploadBackup("firm", new File(["a"], "wrong.csv"))).rejects.toThrow(/dump/);
  const big = new File([], "large.dump");
  Object.defineProperty(big, "size", { value: 2 ** 31 + 1 });
  await expect(uploadBackup("firm", big)).rejects.toThrow(/2 GiB/);
  expect(send).not.toHaveBeenCalled();
});
