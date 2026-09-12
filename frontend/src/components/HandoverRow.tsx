import { Link } from "react-router";

import { formatTimestamp, shortId } from "../tickets/format";
import type { Handover, HandoverResponse } from "../types/api";

export function HandoverRow({
  handover,
  busy,
  onRespond,
}: {
  handover: Handover;
  busy: boolean;
  onRespond: (status: HandoverResponse) => void;
}) {
  return (
    <div className="handover-row">
      <Link to={`/tickets/${handover.ticket_id}`} className="ticket-title">
        Ticket {shortId(handover.ticket_id)}
      </Link>
      <p className="ticket-meta">
        {shortId(handover.from_user)} → {shortId(handover.to_user)}
      </p>
      <p className="ticket-meta">
        {handover.reason?.trim() ? handover.reason : "No reason"}
        {" · "}
        {formatTimestamp(handover.created_at)}
      </p>
      <div className="handover-actions">
        <button
          className="pill pill-inline"
          type="button"
          disabled={busy}
          onClick={() => onRespond("Accepted")}
        >
          Accept
        </button>
        <button
          className="pill pill-inline"
          type="button"
          disabled={busy}
          onClick={() => onRespond("Rejected")}
        >
          Reject
        </button>
      </div>
    </div>
  );
}
