import { describe, expect, it } from "vitest";

import { forceAssignTargets, handoverTargets } from "../src/tickets/handover";
import type { User } from "../src/types/api";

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
