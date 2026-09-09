import { Link } from "react-router";

import { formatSlaLabel, slaKind, statusProgress } from "../tickets/format";
import type { Ticket } from "../types/api";

function CategoryThumb({ category }: { category: string }) {
  const common = {
    width: 22,
    height: 22,
    viewBox: "0 0 24 24",
    fill: "none",
    stroke: "currentColor",
    strokeWidth: 1.6,
    strokeLinecap: "round" as const,
    strokeLinejoin: "round" as const,
    "aria-hidden": true,
  };

  let icon = (
    <svg {...common}>
      <circle cx="12" cy="12" r="7" />
    </svg>
  );
  if (category === "Hardware") {
    icon = (
      <svg {...common}>
        <rect x="4" y="6" width="16" height="10" rx="1" />
        <path d="M8 20h8" />
      </svg>
    );
  } else if (category === "Software") {
    icon = (
      <svg {...common}>
        <rect x="4" y="5" width="16" height="14" rx="1" />
        <path d="M4 9h16" />
      </svg>
    );
  } else if (category === "Network") {
    icon = (
      <svg {...common}>
        <circle cx="6" cy="12" r="2" />
        <circle cx="18" cy="6" r="2" />
        <circle cx="18" cy="18" r="2" />
        <path d="M8 12h8M16.2 7.6 8 12M16.2 16.4 8 12" />
      </svg>
    );
  }

  return <span className="ticket-thumb">{icon}</span>;
}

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
