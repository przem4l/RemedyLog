import { describe, expect, it } from "vitest";

import { routingAssigneeLabel, routingAssignees, routingRuleCopy } from "../src/settings/routing";
import type { User } from "../src/types/api";

function user(id: string, role: string, email = `${id}@ghost.local`): User {
  return { id, created_at: "", updated_at: "", email, role };
}

describe("routing settings", () => {
  it("keeps staff as assignees", () => {
    expect(
      routingAssignees([
        user("client-1", "client"),
        user("junior-1", "junior"),
        user("senior-1", "senior"),
      ]).map((item) => item.id),
    ).toEqual(["junior-1", "senior-1"]);
  });

  it("labels a rule by category and assignee email", () => {
    const users = [user("mid-1", "mid", "mid@ghost.local")];
    expect(
      routingRuleCopy({
        id: "r1",
        assigned_to: "mid-1",
        created_at: "",
        category: "Hardware",
        subcategory: "Printer",
      }),
    ).toBe("Hardware/Printer");
    expect(
      routingRuleCopy({
        id: "r2",
        assigned_to: "mid-1",
        created_at: "",
        category: "Other",
        subcategory: null,
      }),
    ).toBe("Other");
    expect(routingAssigneeLabel(users, "mid-1")).toBe("mid@ghost.local");
    expect(routingAssigneeLabel(users, "missing")).toBe("missing");
  });
});
