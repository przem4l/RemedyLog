import { describe, expect, it } from "vitest";

import { filterVipRoutings, vipClients, vipLine } from "../src/settings/vip";
import type { User } from "../src/types/api";

function user(id: string, role: string, email = `${id}@ghost.local`): User {
  return { id, created_at: "", updated_at: "", email, role };
}

describe("VIP settings", () => {
  it("keeps clients out of the technician picker", () => {
    expect(
      vipClients([
        user("client-1", "client"),
        user("junior-1", "junior"),
        user("admin-1", "admin"),
      ]).map((item) => item.id),
    ).toEqual(["client-1"]);
  });

  it("shows client email then technician email", () => {
    const users = [
      user("c1", "client", "client@ghost.local"),
      user("j1", "junior", "junior@ghost.local"),
    ];
    expect(vipLine({ id: "v1", client_id: "c1", technician_id: "j1", created_at: "" }, users)).toBe(
      "client@ghost.local → junior@ghost.local",
    );
  });
});

describe("filterVipRoutings", () => {
  const users = [
    user("c1", "client", "client@ghost.local"),
    user("c2", "client", "client2@ghost.local"),
    user("j1", "junior", "junior@ghost.local"),
    user("a1", "admin", "admin@ghost.local"),
  ];
  const routes = [
    { id: "v1", client_id: "c1", technician_id: "j1", created_at: "" },
    { id: "v2", client_id: "c2", technician_id: "a1", created_at: "" },
  ];

  it("narrows by client email", () => {
    expect(filterVipRoutings(routes, users, "Client2@", "", "all").map((item) => item.id)).toEqual([
      "v2",
    ]);
  });

  it("narrows by technician email", () => {
    expect(filterVipRoutings(routes, users, "", "junior", "all").map((item) => item.id)).toEqual([
      "v1",
    ]);
  });

  it("narrows by role of either person", () => {
    expect(filterVipRoutings(routes, users, "", "", "admin").map((item) => item.id)).toEqual([
      "v2",
    ]);
    expect(filterVipRoutings(routes, users, "", "", "client").map((item) => item.id)).toEqual([
      "v1",
      "v2",
    ]);
  });

  it("applies role and emails together", () => {
    expect(
      filterVipRoutings(routes, users, "client", "admin", "client").map((item) => item.id),
    ).toEqual(["v2"]);
    expect(filterVipRoutings(routes, users, "client2", "", "junior")).toEqual([]);
  });
});
