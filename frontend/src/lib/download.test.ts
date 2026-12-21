import { afterEach, expect, it, vi } from "vitest";
import { downloadFile } from "./documents";

afterEach(() => {
  vi.unstubAllGlobals();
});

it("refreshes the session once and retries a file download", async () => {
  const send = vi.fn()
    .mockResolvedValueOnce({ ok: false, status: 401, json: async () => ({}) })
    .mockResolvedValueOnce({ ok: true, status: 200 })
    .mockResolvedValueOnce({
      ok: true,
      status: 200,
      headers: { get: () => 'attachment; filename="sales.csv"' },
      blob: async () => new Blob(["a,b"]),
    });
  vi.stubGlobal("fetch", send);
  vi.stubGlobal("URL", { createObjectURL: () => "blob:file", revokeObjectURL: () => {} });
  await downloadFile("/c/firm/sales/invoices/export", null);
  expect(send.mock.calls.map((c) => c[0])).toEqual([
    "/api/v1/c/firm/sales/invoices/export",
    "/api/v1/auth/refresh",
    "/api/v1/c/firm/sales/invoices/export",
  ]);
});
