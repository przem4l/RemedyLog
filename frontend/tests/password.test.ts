import { describe, expect, it } from "vitest";

import { isPasswordValid, passwordChecks } from "../src/auth/password";

describe("passwordChecks", () => {
  it("mirrors the Go rules", () => {
    expect(passwordChecks("short")).toEqual({
      minLength: false,
      uppercase: false,
      number: false,
      special: false,
    });
    expect(isPasswordValid("Strong1!")).toBe(true);
    expect(isPasswordValid("strong1!")).toBe(false);
    expect(isPasswordValid("Strong11")).toBe(false);
  });
});
