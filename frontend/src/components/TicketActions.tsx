import type { TicketAction, TicketActionId } from "../tickets/actions";
import { useConfirmAction } from "./useConfirmAction";

function actionClass(id: TicketActionId, compact?: boolean): string {
  const size = compact ? "pill pill-inline" : "pill";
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
          className={actionClass(primary.id, compact)}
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
              className={actionClass(action.id, compact)}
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
