import { Link } from "react-router";

import { formatTimestamp, shortId } from "../tickets/format";
import type { Handover, User } from "../types/api";
import { formatPerson } from "../users/display";

export function HandoverRow({
  handover,
  users,
  selfId,
  busy,
  actions,
}: {
  handover: Handover;
  users: User[];
  selfId: string;
  busy: boolean;
  actions: { label: string; onClick: () => void }[];
}) {
  return (
    <div className="handover-row">
      <Link to={`/tickets/${handover.ticket_id}`} className="ticket-title">
        Ticket {shortId(handover.ticket_id)}
      </Link>
      <p className="ticket-meta">
        {formatPerson(handover.from_user, users, selfId)} →{" "}
        {formatPerson(handover.to_user, users, selfId)}
      </p>
      <p className="ticket-meta">
        {handover.reason?.trim() ? handover.reason : "No reason"}
        {" · "}
        {formatTimestamp(handover.created_at)}
      </p>
      <div className="handover-actions">
        {actions.map((action) => (
          <button
            key={action.label}
            className="pill pill-inline"
            type="button"
            disabled={busy}
            onClick={action.onClick}
          >
            {action.label}
          </button>
        ))}
      </div>
    </div>
  );
}
