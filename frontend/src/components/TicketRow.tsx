import { Link } from "react-router";

import { formatSlaLabel, slaKind, statusProgress } from "../tickets/format";
import type { Ticket } from "../types/api";
import { CategoryThumb } from "./CategoryThumb";

export function TicketRow({ ticket, now }: { ticket: Ticket; now?: Date }) {
  const at = now ?? new Date();
  const kind = slaKind(ticket, at);
  const sla = formatSlaLabel(ticket, at);
  const category = ticket.subcategory
    ? `${ticket.category}/${ticket.subcategory}`
    : ticket.category;

  return (
    <Link to={`/tickets/${ticket.id}`} className="ticket-row">
      <CategoryThumb category={ticket.category} />
      <span className="ticket-copy">
        <span className="ticket-title">
          {ticket.priority === "Critical" ? <span className="dot-critical" /> : null}
          {ticket.title}
        </span>
        <span className="ticket-meta">
          {ticket.priority} · {category}
          {sla ? (
            <>
              {" · "}
              <span className={`sla-${kind}`}>{sla}</span>
            </>
          ) : null}
          {" · "}
          {statusProgress(ticket.status)}
        </span>
      </span>
    </Link>
  );
}
