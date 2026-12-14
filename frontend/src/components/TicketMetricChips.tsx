import { useEffect, useState } from "react";

import { ticketDetailMetrics } from "../tickets/format";
import type { Ticket } from "../types/api";

// SLA, priority and status chips. Owns the 1 s clock so the SLA countdown
// ticks without re-rendering the rest of the ticket page.
export function TicketMetricChips({ ticket }: { ticket: Ticket }) {
  const [now, setNow] = useState(() => new Date());

  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 1000);
    return () => window.clearInterval(timer);
  }, []);

  return (
    <>
      {ticketDetailMetrics(ticket, now).map((cell) => (
        <span
          key={cell.label}
          className={`chip chip-static${cell.tone && cell.tone !== "default" ? ` chip-${cell.tone}` : ""}`}
        >
          {cell.value}
        </span>
      ))}
    </>
  );
}
