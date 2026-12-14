import type { TicketAction, TicketActionId } from "../tickets/actions";
import { useConfirmAction } from "./useConfirmAction";

const TINTED_ACTIONS: readonly TicketActionId[] = ["restore", "delete_forever", "delete"];

/**
 * The primary lifecycle action is the filled pill, also in the compact ticket-page
 * row; secondary actions stay outline. Compact trash actions keep their tinted
 * inline pills.
 */
export function ticketActionClass(id: TicketActionId, primary: boolean, compact?: boolean): string {
  const filled = primary && (!compact || !TINTED_ACTIONS.includes(id));
  const size = filled ? "pill" : "pill pill-inline";
  if (id === "restore") {
    return `${size} pill-ok`;
  }
  if (id === "delete_forever") {
    return `${size} pill-danger pill-solid`;
  }
  if (id === "delete") {
    return `${size} pill-danger`;
  }
  return size;
}

export function TicketActions({
  primary,
  overflow,
  busy,
  compact,
  onAction,
}: {
  primary: TicketAction | null;
  overflow: TicketAction[];
  busy: boolean;
  compact?: boolean;
  onAction: (id: TicketActionId) => void;
}) {
  const { request, dialog } = useConfirmAction(busy);

  if (!primary && overflow.length === 0) {
    return null;
  }

  return (
    <div className={compact ? "ticket-actions ticket-actions-compact" : "ticket-actions"}>
      {primary ? (
        <button
          className={ticketActionClass(primary.id, true, compact)}
          type="button"
          disabled={busy}
          onClick={() => request(primary.id, () => onAction(primary.id))}
        >
          {primary.label}
        </button>
      ) : null}
      {overflow.length > 0 ? (
        <div className="action-secondary">
          {overflow.map((action) => (
            <button
              key={action.id}
              className={ticketActionClass(action.id, false, compact)}
              type="button"
              disabled={busy}
              onClick={() => request(action.id, () => onAction(action.id))}
            >
              {action.label}
            </button>
          ))}
        </div>
      ) : null}
      {dialog}
    </div>
  );
}
