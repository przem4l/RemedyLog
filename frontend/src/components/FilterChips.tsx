import { queueFiltersFor, type QueueFilter } from "../tickets/metrics";

export function FilterChips({
  value,
  onChange,
  role,
}: {
  value: QueueFilter;
  onChange: (next: QueueFilter) => void;
  role: string;
}) {
  return (
    <div className="chip-row" aria-label="Queue filters">
      {queueFiltersFor(role).map((chip) => (
        <button
          key={chip.id}
          type="button"
          aria-pressed={value === chip.id}
          className={value === chip.id ? "chip active" : "chip"}
          onClick={() => onChange(chip.id)}
        >
          {chip.label}
        </button>
      ))}
    </div>
  );
}
