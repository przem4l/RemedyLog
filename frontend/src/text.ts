/**
 * Text limits of the API (docs/architecture.md section 4.6). The API counts
 * characters (code points); the SPA sends title, description, comment and
 * handover reason trimmed, so the trimmed value is what gets counted.
 */
export const textLimits = {
  title: 255,
  description: 10000,
  comment: 5000,
  handoverReason: 1000,
} as const;

/** Length in code points; an emoji counts 1, where String.length counts 2. */
export function codePointLength(value: string): number {
  return Array.from(value).length;
}

/** Inline error for a value the API would reject as too long, or "". */
export function textLimitError(label: string, value: string, limit: number): string {
  if (codePointLength(value.trim()) <= limit) {
    return "";
  }
  return `${label} is too long (max ${limit} characters).`;
}
