import { describe, expect, it } from "vitest";

import { insertUserByEmail, userRoles } from "../src/settings/users";
import type { User } from "../src/types/api";

function user(id: string, email: string, role = "client"): User {
  return { id, created_at: "", updated_at: "", email, role };
}

describe("user create roles", () => {
  it("offers every API role including client", () => {
    expect(userRoles).toEqual(["client", "junior", "mid", "senior", "admin"]);
  });
});

describe("insertUserByEmail", () => {
  it("keeps the list ordered by email after create", () => {
    expect(
      insertUserByEmail(
        [user("a", "admin@ghost.local", "admin"), user("z", "zed@ghost.local")],
        user("n", "new@ghost.local", "junior"),
      ).map((item) => item.email),
    ).toEqual(["admin@ghost.local", "new@ghost.local", "zed@ghost.local"]);
  });

  it("appends when the email is last", () => {
    expect(
      insertUserByEmail([user("a", "admin@ghost.local")], user("z", "zed@ghost.local")).map(
        (item) => item.id,
      ),
    ).toEqual(["a", "z"]);
  });
});
