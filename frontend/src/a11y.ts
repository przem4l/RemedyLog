/**
 * Space-separated id list for aria-describedby, or undefined when empty, so
 * React drops the attribute instead of rendering an empty one.
 */
export function describedBy(...ids: Array<string | false | null | undefined>): string | undefined {
  const joined = ids.filter(Boolean).join(" ");
  return joined || undefined;
}

/**
 * aria-invalid and aria-describedby for an input whose inline error, when
 * shown, has the id errorId. Other ids (e.g. a rules list) stay described.
 */
export function fieldErrorProps(
  errorId: string,
  hasError: boolean,
  ...otherIds: Array<string | false | null | undefined>
): { "aria-invalid": true | undefined; "aria-describedby": string | undefined } {
  return {
    "aria-invalid": hasError ? true : undefined,
    "aria-describedby": describedBy(hasError && errorId, ...otherIds),
  };
}
