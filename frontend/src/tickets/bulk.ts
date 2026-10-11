import { ApiError } from "../api/client";

export type BulkTicketResult = {
  ok: string[];
  denied: string[];
  failed: string[];
};

export async function runBulkTicketCalls(
  ids: string[],
  call: (id: string) => Promise<unknown>,
): Promise<BulkTicketResult> {
  const ok: string[] = [];
  const denied: string[] = [];
  const failed: string[] = [];
  for (const id of ids) {
    try {
      await call(id);
      ok.push(id);
    } catch (err) {
      if (err instanceof ApiError && err.status === 403) {
        denied.push(id);
      } else {
        failed.push(id);
      }
    }
  }
  return { ok, denied, failed };
}

export function bulkActionFlash(
  action: "delete" | "restore" | "delete_forever",
  result: Pick<BulkTicketResult, "ok" | "denied" | "failed">,
): string {
  const n = result.ok.length;
  const noun = n === 1 ? "ticket" : "tickets";
  let text =
    action === "delete"
      ? `Moved ${n} ${noun} to trash.`
      : action === "restore"
        ? `Restored ${n} ${noun}.`
        : `Permanently deleted ${n} ${noun}.`;
  if (result.denied.length) {
    text += ` ${result.denied.length} denied.`;
  }
  if (result.failed.length) {
    text += ` ${result.failed.length} failed.`;
  }
  return text;
}

export function pruneSelected(selected: string[], visibleIds: string[]): string[] {
  const visible = new Set(visibleIds);
  return selected.filter((id) => visible.has(id));
}

export async function runConfirmedBulkCalls(
  confirmed: boolean,
  ids: string[],
  call: (id: string) => Promise<unknown>,
): Promise<BulkTicketResult | null> {
  if (!confirmed || ids.length === 0) {
    return null;
  }
  return runBulkTicketCalls(ids, call);
}

export function dropBulkSuccess<T extends { id: string }>(items: T[], okIds: string[]): T[] {
  const done = new Set(okIds);
  return items.filter((item) => !done.has(item.id));
}
