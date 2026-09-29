import { queueFiltersFor, type QueueFilter } from "../tickets/metrics";

export function FilterChips({
  value,
  onChange,
  role,
  assigned,
  created,
}: {
  value: QueueFilter;
  onChange: (next: QueueFilter) => void;
  role: string;
  assigned?: boolean;
  created?: boolean;
}) {
  const scoped = Boolean(assigned || created);
  return (
    <div className="chip-row" aria-label="Queue filters">
      {assigned ? (
        <button
          type="button"
          aria-pressed="true"
          className="chip active"
          onClick={() => onChange("all")}
        >
          Assigned
        </button>
      ) : null}
      {created && !assigned ? (
        <button
          type="button"
          aria-pressed="true"
          className="chip active"
          onClick={() => onChange("all")}
        >
          Created
        </button>
      ) : null}
      {queueFiltersFor(role).map((chip) => {
        const on = !scoped && value === chip.id;
        return (
          <button
            key={chip.id}
            type="button"
            aria-pressed={on}
            className={on ? "chip active" : "chip"}
            onClick={() => onChange(chip.id)}
          >
            {chip.label}
          </button>
        );
      })}
    </div>
  );
}
