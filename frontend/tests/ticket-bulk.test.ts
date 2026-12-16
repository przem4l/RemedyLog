import { describe, expect, it, vi } from "vitest";

import { ApiError } from "../src/api/client";
import {
  bulkActionFlash,
  dropBulkSuccess,
  pruneSelected,
  runBulkTicketCalls,
  runConfirmedBulkCalls,
  settleQueueBulkTrash,
  settleTrashBulk,
  trashableTicketIds,
} from "../src/tickets/bulk";
import type { Ticket } from "../src/types/api";

function ticket(id: string, userId: string): Ticket {
  return {
    id,
    created_at: "",
    updated_at: "",
    title: id,
    description: "",
    status: "Open",
    user_id: userId,
    category: "Other",
    subcategory: null,
    priority: "Low",
    is_suspended: false,
  };
}

const junior = { id: "j1", role: "junior" };
const senior = { id: "s1", role: "senior" };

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
    const result = await runBulkTicketCalls(["a", "b", "c", "d"], call);
    expect(result).toEqual({
      ok: ["a", "d"],
      denied: ["b"],
      failed: ["c"],
    });
    expect(call).toHaveBeenCalledTimes(4);
    const list = ["a", "b", "c", "d", "unchecked"].map((id) => ({ id }));
    expect(dropBulkSuccess(list, result.ok)).toEqual([
      { id: "b" },
      { id: "c" },
      { id: "unchecked" },
    ]);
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

  it("runs one call per id once confirmed and reports ok vs denied", async () => {
    const call = vi.fn(async (id: string) => {
      if (id === "b") {
        throw new ApiError(403, "forbidden");
      }
    });
    await expect(runConfirmedBulkCalls(true, ["a", "b", "c"], call)).resolves.toEqual({
      ok: ["a", "c"],
      denied: ["b"],
      failed: [],
    });
    expect(call.mock.calls).toEqual([["a"], ["b"], ["c"]]);
  });

  it("offers only owned tickets to junior bulk trash and every ticket to senior", () => {
    const tickets = [ticket("own", "j1"), ticket("other", "c1"), ticket("assigned", "c2")];
    tickets[2].assigned_to = "j1";
    expect(trashableTicketIds(tickets, junior)).toEqual(["own"]);
    expect(trashableTicketIds(tickets, senior)).toEqual(["own", "other", "assigned"]);
  });

  it("ends queue picking once no trashable ticket remains", () => {
    const tickets = [ticket("own", "j1"), ticket("other", "c1")];
    expect(settleQueueBulkTrash(tickets, ["own"], junior)).toEqual({
      remaining: [tickets[1]],
      endPicking: true,
    });
    expect(settleQueueBulkTrash(tickets, ["own"], senior)).toEqual({
      remaining: [tickets[1]],
      endPicking: false,
    });
    expect(settleQueueBulkTrash(tickets, [], junior).endPicking).toBe(false);
  });

  it("ends trash picking only when the list is empty", () => {
    const tickets = [{ id: "a" }, { id: "b" }];
    expect(settleTrashBulk(tickets, ["a"])).toEqual({
      remaining: [{ id: "b" }],
      endPicking: false,
    });
    expect(settleTrashBulk(tickets, ["a", "b"])).toEqual({ remaining: [], endPicking: true });
  });
});
