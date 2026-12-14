import { formatAuditAction } from "../tickets/audit";
import { formatTimestamp } from "../tickets/format";
import type { AuditLog, User } from "../types/api";
import { formatPerson } from "../users/display";

export function TicketAudit({
  logs,
  userId,
  users,
  error,
}: {
  logs: AuditLog[];
  userId: string;
  users: User[];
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
            {formatPerson(log.user_id, users, userId)}
            {" · "}
            {formatTimestamp(log.created_at)}
          </span>
        </p>
      ))}
      {error ? (
        <p className="error" role="alert">
          {error}
        </p>
      ) : null}
    </details>
  );
}
