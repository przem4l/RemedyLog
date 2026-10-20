import { Link } from "react-router";

import type { InboxSnapshot } from "../types/api";
import { BarList } from "./BarList";
import { formatWaiting, inboxOldest, inboxPriorityRows } from "./overview";

export function InboxCard({ inbox }: { inbox: InboxSnapshot }) {
  const oldest = inboxOldest(inbox);
  const rows = inboxPriorityRows(inbox).filter((row) => row.value > 0);

  return (
    <>
      <p className="muted">
        {inbox.total === 1 ? "1 unassigned ticket." : `${inbox.total} unassigned tickets.`}
      </p>
      <BarList rows={rows} empty="Inbox is empty." />
      {oldest.length > 0 ? (
        <ol className="inbox-oldest">
          {oldest.map((ticket) => (
            <li key={ticket.id}>
              <Link className="link" to={`/tickets/${ticket.id}`}>
                {ticket.title}
              </Link>
              <span className="muted">
                {ticket.priority} · {formatWaiting(ticket.created_at)}
              </span>
            </li>
          ))}
        </ol>
      ) : null}
    </>
  );
}
