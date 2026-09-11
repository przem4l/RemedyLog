import { useState } from "react";

import type { TicketAction, TicketActionId } from "../tickets/actions";

export function TicketActions({
  primary,
  overflow,
  busy,
  onAction,
}: {
  primary: TicketAction | null;
  overflow: TicketAction[];
  busy: boolean;
  onAction: (id: TicketActionId) => void;
}) {
  const [open, setOpen] = useState(false);
  const extras = primary ? overflow : [];
  const visible = primary ? [] : overflow;

  if (!primary && overflow.length === 0) {
    return null;
  }

  return (
    <div className="ticket-actions">
      {primary ? (
        <button className="pill" type="button" disabled={busy} onClick={() => onAction(primary.id)}>
          {primary.label}
        </button>
      ) : null}
      {visible.map((action) => (
        <button
          key={action.id}
          className={visible.length === 1 ? "pill" : "pill pill-inline"}
          type="button"
          disabled={busy}
          onClick={() => onAction(action.id)}
        >
          {action.label}
        </button>
      ))}
      {extras.length > 0 ? (
        <div className="action-more">
          <button
            className="chip"
            type="button"
            aria-expanded={open}
            aria-label="More actions"
            disabled={busy}
            onClick={() => setOpen((current) => !current)}
          >
            …
          </button>
          {open
            ? extras.map((action) => (
                <button
                  key={action.id}
                  className="chip"
                  type="button"
                  disabled={busy}
                  onClick={() => {
                    setOpen(false);
                    onAction(action.id);
                  }}
                >
                  {action.label}
                </button>
              ))
            : null}
        </div>
      ) : null}
    </div>
  );
}
