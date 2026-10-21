import { describe, expect, it } from "vitest";

import { ApiError } from "../src/api/client";
import {
  isPasswordValid,
  passwordRequirementsMessage,
  passwordUpdateError,
  rulePasses,
} from "../src/auth/password";
import type { PasswordPolicy } from "../src/types/api";

const policy: PasswordPolicy = {
  min_length: 8,
  rules: [
    { id: "min_length", label: "At least 8 characters", min_length: 8 },
    { id: "uppercase", label: "One uppercase letter", pattern: "[A-Z]" },
    { id: "number", label: "One number", pattern: "[0-9]" },
    {
      id: "special",
      label: "One special character",
      pattern: "[\\x21-\\x2F\\x3A-\\x40\\x5B-\\x60\\x7B-\\x7E]",
    },
  ],
};

describe("password policy checks", () => {
  it("applies rules from the API payload", () => {
    expect(isPasswordValid("short", policy)).toBe(false);
    expect(isPasswordValid("Strong1!", policy)).toBe(true);
    expect(isPasswordValid("strong1!", policy)).toBe(false);
    expect(isPasswordValid("Strong11", policy)).toBe(false);
    expect(rulePasses("abcdefgh", policy.rules[0])).toBe(true);
    expect(rulePasses("A", policy.rules[1])).toBe(true);
  });

  it("defers to the API when policy has not loaded", () => {
    expect(isPasswordValid("short", null)).toBe(true);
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
