const fieldSelector = [
  "input:not([disabled]):not([type='hidden'])",
  "textarea:not([disabled])",
  "select:not([disabled])",
  "button:not([disabled])",
].join(", ");

/**
 * Move focus into a panel that just replaced the control the user activated,
 * so it does not fall back to <body>. Falls back to `fallback` when the panel
 * has no enabled control yet (for example while it is still loading).
 */
export function focusFirstField(
  root: HTMLElement | null,
  fallback: HTMLElement | null = null,
): void {
  const target = root?.querySelector<HTMLElement>(fieldSelector) ?? fallback;
  target?.focus();
}
