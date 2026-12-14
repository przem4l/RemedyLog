import { describe, expect, it } from "vitest";

import { hourChanges, hourFields, hourValues, settingValueError } from "../src/settings/hours";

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

describe("MAX_UPLOAD_SIZE_BYTES bounds", () => {
  it("accepts integers from 1 to 10485760", () => {
    expect(settingValueError("MAX_UPLOAD_SIZE_BYTES", "1")).toBe("");
    expect(settingValueError("MAX_UPLOAD_SIZE_BYTES", "10485760")).toBe("");
    expect(settingValueError("MAX_UPLOAD_SIZE_BYTES", " 5242880 ")).toBe("");
  });

  it("rejects 0, 10485761 and non-integers", () => {
    const message = "Max upload size must be a whole number of bytes from 1 to 10485760 (10 MiB).";
    for (const value of ["0", "10485761", "1.5", "1e6", "abc", "-1", "0x10", ""]) {
      expect(settingValueError("MAX_UPLOAD_SIZE_BYTES", value), value).toBe(message);
    }
  });

  it("leaves other keys to the API", () => {
    expect(settingValueError("business_days", "1,2,3")).toBe("");
  });
});

describe("hour field labels", () => {
  it("names the upload size unit and cap", () => {
    expect(hourFields.find((field) => field.key === "MAX_UPLOAD_SIZE_BYTES")?.label).toBe(
      "Max upload size (bytes, max 10 MiB)",
    );
  });
});
