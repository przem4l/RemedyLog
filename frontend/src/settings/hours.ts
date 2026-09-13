import type { GlobalSetting } from "../types/api";

export const hourFields = [
  { key: "business_hours_start", label: "Start" },
  { key: "business_hours_end", label: "End" },
  { key: "business_days", label: "Days" },
  { key: "business_timezone", label: "Timezone" },
  { key: "MAX_UPLOAD_SIZE_BYTES", label: "Max upload bytes" },
] as const;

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
