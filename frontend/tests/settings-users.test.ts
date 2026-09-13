import { describe, expect, it } from "vitest";

import { userRoles } from "../src/settings/users";

describe("user create roles", () => {
  it("offers every API role including client", () => {
    expect(userRoles).toEqual(["client", "junior", "mid", "senior", "admin"]);
  });
});
