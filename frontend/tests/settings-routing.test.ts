import { describe, expect, it } from "vitest";

import {
  routingAssigneeLabel,
  routingAssignees,
  routingRuleCopy,
  filterRoutingRules,
} from "../src/settings/routing";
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

describe("filterRoutingRules", () => {
  const users = [
    user("mid-1", "mid", "mid@ghost.local"),
    user("junior-1", "junior", "junior@ghost.local"),
  ];
  const rules = [
    {
      id: "r1",
      assigned_to: "mid-1",
      created_at: "",
      category: "Hardware",
      subcategory: "Printer",
    },
    {
      id: "r2",
      assigned_to: "junior-1",
      created_at: "",
      category: "Software",
      subcategory: "Excel",
    },
    {
      id: "r3",
      assigned_to: "mid-1",
      created_at: "",
      category: "Other",
      subcategory: null,
    },
  ];

  it("narrows by assignee email", () => {
    expect(
      filterRoutingRules(rules, users, "JUNIOR@", "", "", "all").map((item) => item.id),
    ).toEqual(["r2"]);
  });

  it("narrows by category and subcategory together", () => {
    expect(
      filterRoutingRules(rules, users, "", "Hardware", "Printer", "all").map((item) => item.id),
    ).toEqual(["r1"]);
    expect(filterRoutingRules(rules, users, "", "Other", "Printer", "all")).toEqual([]);
  });

  it("does not match a missing subcategory", () => {
    expect(filterRoutingRules(rules, users, "", "", "Excel", "all").map((item) => item.id)).toEqual(
      ["r2"],
    );
  });

  it("narrows by assignee role chip", () => {
    expect(filterRoutingRules(rules, users, "", "", "", "mid").map((item) => item.id)).toEqual([
      "r1",
      "r3",
    ]);
  });

  it("applies role and email together", () => {
    expect(
      filterRoutingRules(rules, users, "ghost", "", "", "junior").map((item) => item.id),
    ).toEqual(["r2"]);
    expect(filterRoutingRules(rules, users, "mid", "", "", "junior")).toEqual([]);
  });
});
