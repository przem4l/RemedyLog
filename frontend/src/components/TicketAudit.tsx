import { formatAuditAction } from "../tickets/audit";
import { formatTimestamp, shortId } from "../tickets/format";
import type { AuditLog } from "../types/api";

export function TicketAudit({
  logs,
  userId,
  error,
}: {
  logs: AuditLog[];
  userId: string;
  error: string;
}) {
  return (
    <details className="audit">
      <summary>Audit{logs.length > 0 ? ` · ${logs.length}` : ""}</summary>
      {logs.length === 0 && !error ? <p className="muted">No audit events yet.</p> : null}
      {logs.map((log) => (
        <p key={log.id} className="audit-row prop-row">
          <span>{formatAuditAction(log.action)}</span>
          <span>
            {log.user_id === userId ? "You" : shortId(log.user_id)}
            {" · "}
            {formatTimestamp(log.created_at)}
          </span>
        </p>
      ))}
      {error ? <p className="error">{error}</p> : null}
    </details>
  );
}
