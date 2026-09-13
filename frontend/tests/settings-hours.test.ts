import { describe, expect, it } from "vitest";

import { hourChanges, hourValues } from "../src/settings/hours";

describe("hours settings", () => {
  it("fills allowlisted keys from GET settings", () => {
    expect(
      hourValues([
        { key: "business_hours_start", value: "09:00", updated_at: "" },
        { key: "ignored", value: "nope", updated_at: "" },
        { key: "MAX_UPLOAD_SIZE_BYTES", value: "5242880", updated_at: "" },
      ]),
    ).toEqual({
      business_hours_start: "09:00",
      business_hours_end: "",
      business_days: "",
      business_timezone: "",
      MAX_UPLOAD_SIZE_BYTES: "5242880",
    });
  });

  it("emits only trimmed changed values", () => {
    const saved = hourValues([
      { key: "business_hours_start", value: "09:00", updated_at: "" },
      { key: "business_hours_end", value: "17:00", updated_at: "" },
    ]);
    expect(
      hourChanges(saved, {
        ...saved,
        business_hours_start: "09:00",
        business_hours_end: " 16:00 ",
        business_days: "   ",
      }),
    ).toEqual([{ key: "business_hours_end", value: "16:00" }]);
  });
});
