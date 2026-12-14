import { describe, expect, it } from "vitest";

import { describedBy, fieldErrorProps } from "../src/a11y";

describe("describedBy", () => {
  it("joins present ids with a space and drops empty ones", () => {
    expect(describedBy("err-1", "rules")).toBe("err-1 rules");
    expect(describedBy(false, "rules", undefined, null, "")).toBe("rules");
  });

  it("returns undefined when no id is left", () => {
    expect(describedBy()).toBeUndefined();
    expect(describedBy(false, undefined)).toBeUndefined();
  });
});

describe("fieldErrorProps", () => {
  it("marks the field invalid and points at the error first", () => {
    expect(fieldErrorProps("err-1", true, "rules")).toEqual({
      "aria-invalid": true,
      "aria-describedby": "err-1 rules",
    });
  });

  it("keeps other descriptions when there is no error", () => {
    expect(fieldErrorProps("err-1", false, "rules")).toEqual({
      "aria-invalid": undefined,
      "aria-describedby": "rules",
    });
    expect(fieldErrorProps("err-1", false)).toEqual({
      "aria-invalid": undefined,
      "aria-describedby": undefined,
    });
  });
});
