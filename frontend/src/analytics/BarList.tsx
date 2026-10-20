import { Link } from "react-router";

import type { CountRow } from "./series";

export function BarList({
  rows,
  empty,
  links,
}: {
  rows: CountRow[];
  empty: string;
  links?: Record<string, string>;
}) {
  if (rows.length === 0) {
    return <p className="muted">{empty}</p>;
  }
  const max = Math.max(1, ...rows.map((row) => Math.abs(row.value)));

  return (
    <ul className="bar-list">
      {rows.map((row) => {
        const to = links?.[row.key];
        const body = (
          <>
            <span className="bar-list-label">{row.label}</span>
            <span className="bar-list-track">
              <span
                className={`bar-list-fill${row.value < 0 ? " is-negative" : ""}`}
                style={{ width: `${Math.round((Math.abs(row.value) / max) * 100)}%` }}
              />
            </span>
            <span className="bar-list-value">{row.value}</span>
          </>
        );
        return (
          <li key={row.key}>
            {to ? (
              <Link to={to} className="bar-list-row">
                {body}
              </Link>
            ) : (
              <div className="bar-list-row">{body}</div>
            )}
          </li>
        );
      })}
    </ul>
  );
}
