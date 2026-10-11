import { Link } from "react-router";

import { canClaimTicket, canOpenTicket } from "../tickets/access";
import { formatPurgeLabel, formatSlaLabel, slaKind, statusProgress } from "../tickets/format";
import type { Ticket } from "../types/api";
import { CategoryThumb } from "./CategoryThumb";

function TicketCopy({ ticket, now }: { ticket: Ticket; now?: Date }) {
  const at = now ?? new Date();
  const kind = ticket.deleted_at ? "muted" : slaKind(ticket, at);
  const sla = ticket.deleted_at ? formatPurgeLabel(ticket, at) : formatSlaLabel(ticket, at);
  const category = ticket.subcategory
    ? `${ticket.category}/${ticket.subcategory}`
    : ticket.category;

  return (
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
  );
}

export function TicketRow({
  ticket,
  user,
  busy,
  onClaim,
  now,
}: {
  ticket: Ticket;
  user: { id: string; role: string };
  busy?: boolean;
  onClaim?: () => void;
  now?: Date;
}) {
  const openable = canOpenTicket(ticket, user);
  const claimable = canClaimTicket(ticket, user);

  const body = (
    <>
      <CategoryThumb category={ticket.category} />
      <TicketCopy ticket={ticket} now={now} />
    </>
  );

  return (
    <div className="ticket-row">
      {openable ? (
        <Link to={`/tickets/${ticket.id}`} className="ticket-main">
          {body}
        </Link>
      ) : (
        <span className="ticket-main">{body}</span>
      )}
      {claimable && onClaim ? (
        <button className="pill pill-inline" type="button" disabled={busy} onClick={onClaim}>
          Assign to me
        </button>
      ) : null}
    </div>
  );
}
