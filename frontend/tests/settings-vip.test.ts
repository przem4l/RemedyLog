import { describe, expect, it } from "vitest";

import { vipClients, vipLine } from "../src/settings/vip";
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
    const users = [user("c1", "client", "client@ghost.local"), user("j1", "junior", "junior@ghost.local")];
    expect(
      vipLine(
        { id: "v1", client_id: "c1", technician_id: "j1", created_at: "" },
        users,
      ),
    ).toBe("client@ghost.local → junior@ghost.local");
  });
});
