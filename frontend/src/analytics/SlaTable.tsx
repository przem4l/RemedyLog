import { Link } from "react-router";

import type { SlaAssigneeRow } from "../types/api";
import { formatPerson } from "../users/display";

export function SlaTable({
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
    <div className="sla-table-wrap">
      <table className="sla-table">
        <thead>
          <tr>
            <th scope="col">Assignee</th>
            <th scope="col">Active</th>
            <th scope="col">Breached</th>
            <th scope="col">At risk</th>
            <th scope="col">Paused</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => {
            const label = formatPerson(row.id, [row]);
            const to = links?.[row.id];
            return (
              <tr key={row.id}>
                <th scope="row">
                  {to ? (
                    <Link className="link" to={to}>
                      {label}
                    </Link>
                  ) : (
                    label
                  )}
                </th>
                <td>{row.active_tickets}</td>
                <td className={row.breached > 0 ? "is-danger" : undefined}>{row.breached}</td>
                <td>{row.at_risk}</td>
                <td className={row.paused > 0 ? "is-warn" : undefined}>{row.paused}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
