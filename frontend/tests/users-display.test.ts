import { describe, expect, it } from "vitest";

import { formatPerson, localPartLabel, userPickerOptions } from "../src/users/display";

const users = [
  { id: "e3068596-ebe4-4abb-a026-19e364916056", email: "admin@ghost.local" },
  { id: "b272703c-1111-4abb-a026-19e364916056", email: "client2@ghost.local" },
];

describe("person labels", () => {
  it("capitalizes the email local part", () => {
    expect(localPartLabel("admin@ghost.local")).toBe("Admin");
    expect(localPartLabel("client2@ghost.local")).toBe("Client2");
    expect(localPartLabel("")).toBe("");
  });

  it("shows You for the signed-in user", () => {
    expect(formatPerson(users[0].id, users, users[0].id)).toBe("You");
  });

  it("shows local-part and short id when the user is in the map", () => {
    expect(formatPerson(users[0].id, users)).toBe("Admin (e3068596)");
    expect(formatPerson(users[1].id, users, users[0].id)).toBe("Client2 (b272703c)");
  });

  it("falls back to the short id when the user is missing", () => {
    expect(formatPerson("deadbeef-0000-0000-0000-000000000000", users)).toBe("deadbeef");
  });
});

describe("user picker options", () => {
  it("starts with an empty Choose option so nothing is preselected", () => {
    expect(userPickerOptions(users)).toEqual([
      { value: "", label: "Choose…" },
      { value: users[0].id, label: "admin@ghost.local" },
      { value: users[1].id, label: "client2@ghost.local" },
    ]);
  });
});
