import { ApiError } from "../api/client";

// Outcome of loading one independent page section (comments, attachments,
// audit, handover lists). Never rejects, so several sections can load in
// parallel and each one reports its own error.
export type SectionResult<T> = { ok: true; value: T } | { ok: false; error: string };

// Prefers the API message; anything else (network, parse) gets the fallback.
export function sectionError(err: unknown, fallback: string): string {
  return err instanceof ApiError ? err.message : fallback;
}

export async function loadSection<T>(
  load: () => Promise<T>,
  fallback: string,
): Promise<SectionResult<T>> {
  try {
    return { ok: true, value: await load() };
  } catch (err) {
    return { ok: false, error: sectionError(err, fallback) };
  }
}

export type TicketLoadFailure =
  { redirect: false; error: string } | { redirect: true; flash: string };

// A ticket the viewer may not see (403) or that is gone (404) sends them back
// to the queue with the API message as a flash; other errors stay on the page.
export function ticketLoadFailure(err: unknown): TicketLoadFailure {
  const message = sectionError(err, "Something went wrong.");
  if (err instanceof ApiError && (err.status === 403 || err.status === 404)) {
    return { redirect: true, flash: message };
  }
  return { redirect: false, error: message };
}
