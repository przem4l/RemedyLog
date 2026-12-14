import { describe, expect, it } from "vitest";

import { codePointLength, textLimitError, textLimits } from "../src/text";

describe("text limits", () => {
  it("match the API limits in docs/architecture.md section 4.6", () => {
    expect(textLimits).toEqual({
      title: 255,
      description: 10000,
      comment: 5000,
      handoverReason: 1000,
    });
  });

  it("counts code points, not UTF-16 units", () => {
    expect(codePointLength("\u{1F600}")).toBe(1);
    expect("\u{1F600}".length).toBe(2);
    expect(codePointLength("a\u{1F600}b")).toBe(3);
  });

  it("accepts an emoji title of 255 code points and rejects 256", () => {
    const ok = "\u{1F600}".repeat(255);
    expect(ok.length).toBe(510);
    expect(textLimitError("Title", ok, textLimits.title)).toBe("");
    expect(textLimitError("Title", ok + "\u{1F600}", textLimits.title)).toBe(
      "Title is too long (max 255 characters).",
    );
  });

  it("counts the trimmed value the SPA sends", () => {
    const value = `  ${"x".repeat(1000)}  \n`;
    expect(textLimitError("Reason", value, textLimits.handoverReason)).toBe("");
    expect(textLimitError("Reason", value + "x", textLimits.handoverReason)).not.toBe("");
  });
});
