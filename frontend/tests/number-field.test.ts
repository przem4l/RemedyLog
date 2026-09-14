import { describe, expect, it } from "vitest";

import { bumpNumber } from "../src/components/NumberField";

describe("bumpNumber", () => {
  it("increments and decrements integers", () => {
    expect(bumpNumber("4", 1, 1)).toBe("5");
    expect(bumpNumber("4", -1, 1)).toBe("3");
  });

  it("stops at min and max", () => {
    expect(bumpNumber("1", -1, 1, 10)).toBe("1");
    expect(bumpNumber("10", 1, 1, 10)).toBe("10");
  });

  it("starts from min when empty and incrementing", () => {
    expect(bumpNumber("", 1, 1)).toBe("1");
  });
});
