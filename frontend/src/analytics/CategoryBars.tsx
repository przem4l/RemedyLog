import { useState } from "react";

import {
  bottleneckBarPercent,
  bottleneckLegend,
  bottleneckMax,
  groupBottlenecks,
  subcategoryLabel,
} from "./overview";
import type { BottleneckRow } from "../types/api";

export function CategoryBars({ rows }: { rows: BottleneckRow[] }) {
  const groups = groupBottlenecks(rows);
  if (groups.length === 0) {
    return <p className="queue-empty muted">No tickets</p>;
  }

  const max = bottleneckMax(rows);
  const legend = bottleneckLegend(groups);
  const colorOf = (subcategory: string | null) =>
    legend.find((item) => item.label === subcategoryLabel(subcategory))?.color ?? legend[0]?.color;

  return (
    <div className="category-bars">
      {groups.map((group) => (
        <CategoryBarRow key={group.category} group={group} max={max} colorOf={colorOf} />
      ))}
      <ul className="category-legend">
        {legend.map((item) => (
          <li key={item.label}>
            <span className="category-legend-swatch" style={{ background: item.color }} />
            {item.label}
          </li>
        ))}
      </ul>
    </div>
  );
}

function CategoryBarRow({
  group,
  max,
  colorOf,
}: {
  group: {
    category: string;
    total: number;
    segments: { subcategory: string | null; ticket_count: number }[];
  };
  max: number;
  colorOf: (subcategory: string | null) => string | undefined;
}) {
  const [active, setActive] = useState<number | null>(null);
  const segment = active !== null ? group.segments[active] : null;

  return (
    <div className="category-bar-row">
      <p className="trend-row-label">
        <span>{group.category}</span>
        <span className="trend-hover-stat">
          <span className="trend-hover-label">
            {segment ? subcategoryLabel(segment.subcategory) : "Total"}
          </span>
          <span className="trend-hover-value trend-hover-value-created">
            {segment ? segment.ticket_count : group.total}
          </span>
        </span>
      </p>
      <div className="category-bar-track">
        <div
          className="category-bar-stack"
          style={{ width: `${bottleneckBarPercent(group.total, max)}%` }}
        >
          {group.segments.map((item, index) => (
            <span
              key={`${item.subcategory ?? "none"}-${index}`}
              className={`category-bar-seg${active === index ? " is-active" : ""}`}
              style={{
                flexGrow: item.ticket_count,
                background: colorOf(item.subcategory),
              }}
              title={`${subcategoryLabel(item.subcategory)} · ${item.ticket_count}`}
              onPointerEnter={() => setActive(index)}
              onPointerLeave={() => setActive((current) => (current === index ? null : current))}
            />
          ))}
        </div>
      </div>
    </div>
  );
}
