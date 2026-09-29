import { describe, expect, it } from "vitest";

import {
  filterUsers,
  insertUserByEmail,
  userAccountPath,
  userRoles,
  userTicketsPath,
} from "../src/settings/users";
import type { User } from "../src/types/api";

function user(id: string, email: string, role = "client"): User {
  return { id, created_at: "", updated_at: "", email, role };
}

describe("user list links", () => {
  it("opens account and tickets for staff vs clients", () => {
    const id = "11111111-1111-1111-1111-111111111111";
    expect(userAccountPath(id)).toBe(`/account/${id}`);
    expect(userTicketsPath("junior", id)).toBe(`/?assigned=${id}&status=Open`);
    expect(userTicketsPath("mid", id)).toBe(`/?assigned=${id}&status=Open`);
    expect(userTicketsPath("client", id)).toBe(`/?user_id=${id}`);
  });
});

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

describe("filterUsers", () => {
  const people = [
    user("8d95635e-aaaa-4bbb-cccc-ddddeeeeffff", "admin@ghost.local", "admin"),
    user("17ab94cc-1111-4bbb-cccc-ddddeeeeffff", "client@ghost.local"),
    user("c70342a3-2222-4bbb-cccc-ddddeeeeffff", "junior@ghost.local", "junior"),
  ];

  it("narrows by email only", () => {
    expect(filterUsers(people, "Admin@", "", "all").map((item) => item.email)).toEqual([
      "admin@ghost.local",
    ]);
  });

  it("narrows by id or the short id shown in the list", () => {
    expect(filterUsers(people, "", "8d95635e", "all").map((item) => item.email)).toEqual([
      "admin@ghost.local",
    ]);
    expect(filterUsers(people, "", "c70342a3-2222", "all").map((item) => item.email)).toEqual([
      "junior@ghost.local",
    ]);
  });

  it("narrows by role chip", () => {
    expect(filterUsers(people, "", "", "junior").map((item) => item.email)).toEqual([
      "junior@ghost.local",
    ]);
  });

  it("applies role and email together", () => {
    expect(filterUsers(people, "ghost", "", "client").map((item) => item.email)).toEqual([
      "client@ghost.local",
    ]);
    expect(filterUsers(people, "admin", "", "client")).toEqual([]);
  });

  it("returns everyone when filters are blank", () => {
    expect(filterUsers(people, "  ", "", "all").map((item) => item.email)).toEqual([
      "admin@ghost.local",
      "client@ghost.local",
      "junior@ghost.local",
    ]);
  });
});
