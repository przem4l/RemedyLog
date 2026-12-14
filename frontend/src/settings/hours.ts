import type { GlobalSetting } from "../types/api";

export const hourFields = [
  { key: "business_hours_start", label: "Start" },
  { key: "business_hours_end", label: "End" },
  { key: "business_days", label: "Days" },
  { key: "business_timezone", label: "Timezone" },
  { key: "MAX_UPLOAD_SIZE_BYTES", label: "Max upload size (bytes, max 10 MiB)" },
] as const;

/** Largest MAX_UPLOAD_SIZE_BYTES the API accepts (maxUploadSizeCap, 10 MiB). */
export const maxUploadSizeCap = 10 * 1024 * 1024;

/**
 * Inline error for a setting value the API would reject with 400, or "".
 * Only MAX_UPLOAD_SIZE_BYTES is checked here (strconv.ParseInt, 1..cap);
 * the API validates business hours itself.
 */
export function settingValueError(key: string, value: string): string {
  if (key !== "MAX_UPLOAD_SIZE_BYTES") {
    return "";
  }
  const trimmed = value.trim();
  const n = /^[+-]?\d+$/.test(trimmed) ? Number(trimmed) : NaN;
  if (Number.isInteger(n) && n >= 1 && n <= maxUploadSizeCap) {
    return "";
  }
  return `Max upload size must be a whole number of bytes from 1 to ${maxUploadSizeCap} (10 MiB).`;
}

export type HourFieldKey = (typeof hourFields)[number]["key"];

export function hourValues(settings: GlobalSetting[]): Record<HourFieldKey, string> {
  const values = Object.fromEntries(hourFields.map((field) => [field.key, ""])) as Record<
    HourFieldKey,
    string
  >;
  for (const setting of settings) {
    if (setting.key in values) {
      values[setting.key as HourFieldKey] = setting.value;
    }
  }
  return values;
}

export function hourChanges(
  saved: Record<HourFieldKey, string>,
  next: Record<HourFieldKey, string>,
): { key: HourFieldKey; value: string }[] {
  return hourFields.flatMap((field) => {
    const value = next[field.key].trim();
    if (!value || value === saved[field.key]) {
      return [];
    }
    return [{ key: field.key, value }];
  });
}
