import { describe, expect, it, vi } from "vitest";

import { ApiError } from "../src/api/client";
import {
  bulkActionFlash,
  dropBulkSuccess,
  pruneSelected,
  runBulkTicketCalls,
  runConfirmedBulkCalls,
} from "../src/tickets/bulk";

describe("bulk ticket calls", () => {
  it("keeps going after a 403 and reports ok vs denied", async () => {
    const call = vi.fn(async (id: string) => {
      if (id === "b") {
        throw new ApiError(403, "forbidden");
      }
      if (id === "c") {
        throw new ApiError(500, "boom");
      }
    });
    await expect(runBulkTicketCalls(["a", "b", "c", "d"], call)).resolves.toEqual({
      ok: ["a", "d"],
      denied: ["b"],
      failed: ["c"],
    });
    expect(call).toHaveBeenCalledTimes(4);
  });

  it("formats the list flash", () => {
    expect(bulkActionFlash("delete", { ok: ["a", "b"], denied: ["c"], failed: [] })).toBe(
      "Moved 2 tickets to trash. 1 denied.",
    );
    expect(bulkActionFlash("restore", { ok: ["a"], denied: [], failed: [] })).toBe(
      "Restored 1 ticket.",
    );
    expect(bulkActionFlash("delete_forever", { ok: [], denied: ["x"], failed: ["y"] })).toBe(
      "Permanently deleted 0 tickets. 1 denied. 1 failed.",
    );
  });

  it("drops selected ids that are no longer on the list", () => {
    expect(pruneSelected(["a", "b", "c"], ["b", "d"])).toEqual(["b"]);
  });

  it("does not call the API without confirm or with an empty selection", async () => {
    const call = vi.fn();
    await expect(runConfirmedBulkCalls(false, ["a", "b"], call)).resolves.toBeNull();
    await expect(runConfirmedBulkCalls(true, [], call)).resolves.toBeNull();
    expect(call).not.toHaveBeenCalled();
  });

  it("only sends selected ids and drops those that succeeded", async () => {
    const call = vi.fn(async (id: string) => {
      if (id === "keep") {
        throw new ApiError(403, "forbidden");
      }
    });
    const visible = ["keep", "gone", "unchecked"];
    const selected = pruneSelected(["keep", "gone"], visible);
    expect(selected).toEqual(["keep", "gone"]);
    const result = await runConfirmedBulkCalls(true, selected, call);
    expect(call.mock.calls.map((item) => item[0])).toEqual(["keep", "gone"]);
    expect(call).not.toHaveBeenCalledWith("unchecked");
    const list = visible.map((id) => ({ id }));
    expect(dropBulkSuccess(list, result?.ok ?? [])).toEqual([{ id: "keep" }, { id: "unchecked" }]);
  });
});
