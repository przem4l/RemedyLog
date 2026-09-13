import { NavLink } from "react-router";

import { dockItems } from "../rbac";

function Icon({ name }: { name: string }) {
  const common = {
    width: 22,
    height: 22,
    viewBox: "0 0 24 24",
    fill: "none",
    stroke: "currentColor",
    strokeWidth: 1.6,
    strokeLinecap: "round" as const,
    strokeLinejoin: "round" as const,
    "aria-hidden": true,
  };

  switch (name) {
    case "home":
      return (
        <svg {...common}>
          <path d="M4 10.5 12 4l8 6.5V20H4z" />
        </svg>
      );
    case "new":
      return (
        <svg {...common}>
          <path d="M12 5v14M5 12h14" />
        </svg>
      );
    case "handovers":
      return (
        <svg {...common}>
          <path d="M16 3h5v5M8 21H3v-5M21 3l-7 7M3 21l7-7" />
        </svg>
      );
    case "analytics":
      return (
        <svg {...common}>
          <path d="M4 19V5M4 19h16M8 15v4M12 11v8M16 8v11" />
        </svg>
      );
    case "settings":
      return (
        <svg {...common}>
          <circle cx="12" cy="12" r="3" />
          <path d="M12 3v2.5M12 18.5V21M4.9 6.5l2.1 1.2M17 16.3l2.1 1.2M3 12h2.5M18.5 12H21M4.9 17.5 7 16.3M17 7.7l2.1-1.2" />
        </svg>
      );
    default:
      return (
        <svg {...common}>
          <circle cx="12" cy="8" r="3" />
          <path d="M5 19c1.5-3 4-4.5 7-4.5S17.5 16 19 19" />
        </svg>
      );
  }
}

export function Dock({ role }: { role: string }) {
  const items = dockItems(role);

  return (
    <nav className="dock" aria-label="Main">
      {items.map((item) => (
        <NavLink
          key={item.id}
          to={item.to}
          end={item.to === "/" || item.to === "/me"}
          className={({ isActive }) => (isActive ? "dock-link active" : "dock-link")}
        >
          <Icon name={item.id} />
          <span>{item.label}</span>
        </NavLink>
      ))}
    </nav>
  );
}
