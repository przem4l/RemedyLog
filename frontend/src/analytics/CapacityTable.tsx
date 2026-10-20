import { Link } from "react-router";

import type { SlaAssigneeRow } from "../types/api";
import { formatPerson } from "../users/display";
import {
  capacityBarTone,
  capacityFillPercent,
  capacityIsUncapped,
  capacityLoadLabel,
} from "./overview";

export function CapacityTable({
  rows,
  links,
}: {
  rows: SlaAssigneeRow[];
  links?: Record<string, string>;
}) {
  if (rows.length === 0) {
    return <p className="muted">No technicians.</p>;
  }

  return (
    <ul className="capacity-list">
      <li className="capacity-head">
        <span>Assignee</span>
        <span />
        <span>Load</span>
        <span>Breached</span>
      </li>
      {rows.map((row) => {
        const label = formatPerson(row.id, [row]);
        const to = links?.[row.id];
        const uncapped = capacityIsUncapped(row.cap);
        const fill = capacityFillPercent(row.active_tickets, row.cap);
        const tone = capacityBarTone(row.active_tickets, row.cap);
        const body = (
          <>
            <span className="capacity-name">{label}</span>
            {uncapped ? (
              <span className="capacity-track is-empty" />
            ) : (
              <span className="capacity-track">
                <span
                  className={`capacity-fill${tone ? ` ${tone}` : ""}`}
                  style={{ width: `${fill}%` }}
                />
              </span>
            )}
            <span className="capacity-load">{capacityLoadLabel(row.active_tickets, row.cap)}</span>
            <span className={`capacity-breach${row.breached > 0 ? " is-danger" : ""}`}>
              {row.breached}
            </span>
          </>
        );
        return (
          <li key={row.id}>
            {to ? (
              <Link className="capacity-row" to={to}>
                {body}
              </Link>
            ) : (
              <div className="capacity-row">{body}</div>
            )}
          </li>
        );
      })}
    </ul>
  );
}
