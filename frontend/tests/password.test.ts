import { describe, expect, it } from "vitest";

import { ApiError } from "../src/api/client";
import {
  isPasswordValid,
  passwordChecks,
  passwordRequirementsMessage,
  passwordUpdateError,
} from "../src/auth/password";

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

describe("passwordUpdateError", () => {
  it("maps API status to the same copy as the password forms", () => {
    expect(passwordUpdateError(new ApiError(429, "Too many requests"))).toBe(
      "Wait a moment, then try again.",
    );
    expect(passwordUpdateError(new ApiError(401, "Incorrect email or password"))).toBe(
      "Incorrect email or password",
    );
    expect(passwordUpdateError(new Error("nope"))).toBe("Something went wrong.");
  });

  it("shows a 400 from the API, not the local requirements copy", () => {
    const fromApi = new ApiError(
      400,
      "password must contain at least one uppercase letter, one number, and one special character",
    );
    expect(passwordUpdateError(fromApi)).toBe(fromApi.message);
    expect(passwordUpdateError(fromApi)).not.toBe(passwordRequirementsMessage);
  });
});
