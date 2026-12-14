export type ResetTokenSplit = {
  /** The reset token from the query, trimmed; "" when there is none. */
  token: string;
  /** The query without any token parameter ("" or "?..."). */
  search: string;
  /** Whether the query had a token parameter to drop. */
  hadToken: boolean;
};

/**
 * Splits the reset token off a location.search string. The reset page reads
 * the token once and then replaces the URL with `search`, so the token does
 * not stay in the address bar, the history, or a Referer.
 */
export function takeResetToken(search: string): ResetTokenSplit {
  const params = new URLSearchParams(search);
  const hadToken = params.has("token");
  const token = params.get("token")?.trim() ?? "";
  params.delete("token");
  const rest = params.toString();
  return { token, search: rest ? `?${rest}` : "", hadToken };
}
