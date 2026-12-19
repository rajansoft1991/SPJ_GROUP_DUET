import { onlineManager, useMutation } from "@tanstack/react-query";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { Providers } from "./providers";

it("reports an offline write failure and waits for an explicit retry after reconnect", async () => {
  const request = vi.fn(async () => {
    if (!onlineManager.isOnline()) throw new TypeError("Network unreachable");
  });
  function Editor() {
    const save = useMutation({ mutationFn: request });
    return (
      <button disabled={save.isPending} onClick={() => save.mutate()}>
        {save.isError ? "Retry" : save.isSuccess ? "Saved" : "Save"}
      </button>
    );
  }
  const initial = onlineManager.isOnline();
  onlineManager.setOnline(false);
  try {
    render(<Providers><Editor /></Providers>);
    fireEvent.click(screen.getByText("Save"));
    const retry = await screen.findByText("Retry");
    expect(request).toHaveBeenCalledOnce();
    await act(async () => { onlineManager.setOnline(true); });
    expect(request).toHaveBeenCalledOnce();
    fireEvent.click(retry);
    await screen.findByText("Saved");
    expect(request).toHaveBeenCalledTimes(2);
  } finally {
    onlineManager.setOnline(initial);
  }
});
