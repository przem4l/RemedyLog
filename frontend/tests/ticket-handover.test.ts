import { describe, expect, it, vi } from "vitest";

import { ApiError } from "../src/api/client";
import {
  defaultHandoverTicketId,
  forceAssignTargets,
  handoverAssignedTickets,
  handoverEligibleTickets,
  handoverTargets,
  reloadHandoversAfterConflict,
  requestHandoverFromList,
} from "../src/tickets/handover";
import type { Handover, Ticket, User } from "../src/types/api";

function user(id: string, role: string, email = `${id}@ghost.local`): User {
  return {
    id,
    created_at: "",
    updated_at: "",
    email,
    role,
  };
}

describe("handover targets", () => {
  it("keeps staff other than the current user", () => {
    const users = [
      user("me", "junior"),
      user("mid-1", "mid"),
      user("client-1", "client"),
      user("senior-1", "senior"),
    ];
    expect(handoverTargets(users, "me").map((item) => item.id)).toEqual(["mid-1", "senior-1"]);
  });
});

function ticket(overrides: Partial<Ticket> = {}): Ticket {
  return {
    id: "t1",
    created_at: "",
    updated_at: "",
    title: "x",
    description: "",
    status: "Open",
    user_id: "client-1",
    category: "Hardware",
    subcategory: null,
    priority: "Low",
    assigned_to: "me",
    is_suspended: false,
    ...overrides,
  };
}

describe("handover eligible tickets", () => {
  it("keeps my open assigned tickets that are not pending", () => {
    const tickets = [
      ticket({ id: "ok" }),
      ticket({ id: "other", assigned_to: "them" }),
      ticket({ id: "solved", status: "Solved" }),
      ticket({ id: "paused", is_suspended: true }),
      ticket({ id: "trashed", deleted_at: "2026-01-01T00:00:00Z" }),
      ticket({ id: "pending" }),
    ];
    expect(handoverAssignedTickets(tickets, "me").map((item) => item.id)).toEqual([
      "ok",
      "pending",
    ]);
    expect(handoverEligibleTickets(tickets, "me", ["pending"]).map((item) => item.id)).toEqual([
      "ok",
    ]);
    expect(defaultHandoverTicketId(tickets, "me", ["pending"])).toBe("ok");
    expect(defaultHandoverTicketId(tickets, "me", ["ok", "pending"])).toBe("ok");
    expect(defaultHandoverTicketId(tickets, "nobody")).toBe("");
  });
});

describe("handovers page create flow", () => {
  function handover(id: string, ticketId: string): Handover {
    return {
      id,
      ticket_id: ticketId,
      from_user: "me",
      to_user: "mid-1",
      status: "Pending",
      reason: "need backup",
      created_at: "",
      updated_at: "",
    };
  }

  it("creates then reloads pending for the current user", async () => {
    const created = handover("h1", "ok");
    const createHandover = vi.fn().mockResolvedValue(created);
    const listPending = vi.fn().mockResolvedValue([created]);
    const listAll = vi.fn();
    await expect(
      requestHandoverFromList({
        ticketId: "ok",
        toUser: "mid-1",
        reason: "need backup",
        createHandover,
        listPending,
      }),
    ).resolves.toEqual({ created: true, mine: [created] });
    expect(createHandover).toHaveBeenCalledWith("ok", "mid-1", "need backup");
    expect(listPending).toHaveBeenCalledOnce();
    expect(listAll).not.toHaveBeenCalled();
  });

  it("reloads all pending after create when the viewer can list them", async () => {
    const created = handover("h1", "ok");
    const createHandover = vi.fn().mockResolvedValue(created);
    const listPending = vi.fn().mockResolvedValue([]);
    const listAll = vi.fn().mockResolvedValue([created]);
    await expect(
      requestHandoverFromList({
        ticketId: "ok",
        toUser: "mid-1",
        reason: "need backup",
        createHandover,
        listPending,
        listAll,
      }),
    ).resolves.toEqual({ created: true, mine: [], all: [created] });
    expect(listPending).toHaveBeenCalledOnce();
    expect(listAll).toHaveBeenCalledOnce();
  });

  it("does not create when the ticket already has a pending handover", async () => {
    const createHandover = vi.fn();
    const listPending = vi.fn();
    await expect(
      requestHandoverFromList({
        ticketId: "pending",
        toUser: "mid-1",
        reason: "need backup",
        pendingTicketIds: ["pending"],
        createHandover,
        listPending,
      }),
    ).resolves.toEqual({ created: false, mine: [] });
    expect(createHandover).not.toHaveBeenCalled();
    expect(listPending).not.toHaveBeenCalled();
  });
});

describe("force assign targets", () => {
  it("keeps staff and drops the current assignee", () => {
    const users = [
      user("senior-1", "senior"),
      user("mid-1", "mid"),
      user("junior-1", "junior"),
      user("client-1", "client"),
    ];
    expect(forceAssignTargets(users, "mid-1").map((item) => item.id)).toEqual([
      "senior-1",
      "junior-1",
    ]);
    expect(forceAssignTargets(users).map((item) => item.id)).toEqual([
      "senior-1",
      "mid-1",
      "junior-1",
    ]);
  });
});

describe("handover lists after a failed action", () => {
  const pending: Handover = {
    id: "h2",
    ticket_id: "t2",
    from_user: "me",
    to_user: "mid-1",
    status: "Pending",
    reason: null,
    created_at: "",
    updated_at: "",
  };

  it("reloads both lists after a 409, so cancelled handovers disappear", async () => {
    const listPending = vi.fn().mockResolvedValue([pending]);
    const listAll = vi.fn().mockResolvedValue([pending]);
    await expect(
      reloadHandoversAfterConflict(new ApiError(409, "cancelled"), listPending, listAll),
    ).resolves.toEqual({ mine: [pending], all: [pending] });
    expect(listPending).toHaveBeenCalledOnce();
    expect(listAll).toHaveBeenCalledOnce();
  });

  it("skips the all-pending list for viewers who cannot list it", async () => {
    const listPending = vi.fn().mockResolvedValue([]);
    await expect(
      reloadHandoversAfterConflict(new ApiError(409, "changed"), listPending),
    ).resolves.toEqual({ mine: [] });
  });

  it("leaves the lists alone for other errors or a failed reload", async () => {
    const listPending = vi.fn().mockResolvedValue([]);
    await expect(
      reloadHandoversAfterConflict(new ApiError(500, "boom"), listPending),
    ).resolves.toBeNull();
    await expect(
      reloadHandoversAfterConflict(new Error("network"), listPending),
    ).resolves.toBeNull();
    expect(listPending).not.toHaveBeenCalled();
    const failing = vi.fn().mockRejectedValue(new ApiError(500, "down"));
    await expect(
      reloadHandoversAfterConflict(new ApiError(409, "changed"), failing),
    ).resolves.toBeNull();
  });
});
