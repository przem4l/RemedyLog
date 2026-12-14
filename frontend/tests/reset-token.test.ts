import { describe, expect, it } from "vitest";

import { takeResetToken } from "../src/auth/resetToken";

describe("takeResetToken", () => {
  it("reads the token and drops it from the query", () => {
    expect(takeResetToken("?token=abc123")).toEqual({
      token: "abc123",
      search: "",
      hadToken: true,
    });
  });

  it("keeps other query parameters", () => {
    expect(takeResetToken("?from=mail&token=abc123&x=1")).toEqual({
      token: "abc123",
      search: "?from=mail&x=1",
      hadToken: true,
    });
  });

  it("trims the token and decodes it", () => {
    expect(takeResetToken("?token=%20ab%2Bc%20").token).toBe("ab+c");
  });

  it("drops every token parameter", () => {
    expect(takeResetToken("?token=a&token=b")).toEqual({ token: "a", search: "", hadToken: true });
  });

  it("leaves a query without a token alone", () => {
    expect(takeResetToken("?x=1")).toEqual({ token: "", search: "?x=1", hadToken: false });
    expect(takeResetToken("")).toEqual({ token: "", search: "", hadToken: false });
  });
});
