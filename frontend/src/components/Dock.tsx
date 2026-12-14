import { useEffect, useRef, useState } from "react";
import { NavLink, useLocation } from "react-router";

import { BrandWordmark } from "./BrandWordmark";
import { dockItems, type DockItem } from "../rbac";

function Icon({ name }: { name: string }) {
  const common = {
    width: 16,
    height: 16,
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
          <path d="M9.594 3.94c.09-.542.56-.94 1.11-.94h2.593c.55 0 1.02.398 1.11.94l.213 1.281c.063.374.313.686.645.87.074.04.147.083.22.127.325.196.72.257 1.075.124l1.217-.456a1.125 1.125 0 0 1 1.37.49l1.296 2.247a1.125 1.125 0 0 1-.26 1.431l-1.003.827c-.293.241-.438.613-.43.992a6.9 6.9 0 0 1 0 .255c-.008.378.137.75.43.991l1.004.827c.424.35.534.954.26 1.43l-1.298 2.247a1.125 1.125 0 0 1-1.369.491l-1.217-.456c-.355-.133-.75-.072-1.076.124a6.5 6.5 0 0 1-.22.128c-.331.183-.581.495-.644.869l-.213 1.28c-.09.543-.56.941-1.11.941h-2.594c-.55 0-1.02-.398-1.11-.94l-.213-1.281c-.062-.374-.312-.686-.644-.87a6.5 6.5 0 0 1-.22-.127c-.325-.196-.72-.257-1.076-.124l-1.217.456a1.125 1.125 0 0 1-1.369-.49l-1.297-2.247a1.125 1.125 0 0 1 .26-1.431l1.004-.827c.292-.24.437-.613.43-.991a7 7 0 0 1 0-.255c.007-.378-.138-.75-.43-.992l-1.004-.827a1.125 1.125 0 0 1-.26-1.43l1.297-2.247a1.125 1.125 0 0 1 1.37-.491l1.216.456c.356.133.751.072 1.076-.124.072-.044.146-.087.22-.128.332-.183.582-.495.644-.869z" />
          <circle cx="12" cy="12" r="3" />
        </svg>
      );
    case "trash":
      return (
        <svg {...common}>
          <path d="m14.74 9-.346 9m-4.788 0L9.26 9m9.968-3.21c.342.052.682.107 1.022.166m-1.022-.165L18.16 19.673a2.25 2.25 0 0 1-2.244 2.077H8.084a2.25 2.25 0 0 1-2.244-2.077L4.772 5.79m14.456 0a48.108 48.108 0 0 0-3.478-.397m-12 .562c.34-.059.68-.114 1.022-.165m0 0a48.11 48.11 0 0 1 3.478-.397m7.5 0v-.916c0-1.18-.91-2.164-2.09-2.201a51.964 51.964 0 0 0-3.32 0c-1.18.037-2.09 1.022-2.09 2.201v.916m7.5 0a48.667 48.667 0 0 0-7.5 0" />
        </svg>
      );
    case "account":
      return (
        <svg {...common}>
          <circle cx="12" cy="8" r="3" />
          <path d="M5 19c1.5-3 4-4.5 7-4.5S17.5 16 19 19" />
        </svg>
      );
    default:
      return (
        <svg {...common}>
          <circle cx="12" cy="12" r="8" />
        </svg>
      );
  }
}

function MenuIcon() {
  return (
    <svg
      width={16}
      height={16}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.6}
      strokeLinecap="round"
      aria-hidden
    >
      <path d="M4 7h16M4 12h16M4 17h16" />
    </svg>
  );
}

function DockLink({ item }: { item: DockItem }) {
  return (
    <NavLink
      to={item.to}
      end={item.to === "/"}
      className={({ isActive }) => (isActive ? "dock-link active" : "dock-link")}
    >
      <Icon name={item.id} />
      <span>{item.label}</span>
    </NavLink>
  );
}

export function Dock({ role }: { role: string }) {
  const items = dockItems(role);
  const primary = items.filter((item) => item.id !== "trash" && item.id !== "account");
  const footer = items.filter((item) => item.id === "trash" || item.id === "account");
  const location = useLocation();
  const [menuFor, setMenuFor] = useState<string | null>(null);
  const open = menuFor === location.pathname;
  const menuButton = useRef<HTMLButtonElement>(null);
  const nav = useRef<HTMLElement>(null);

  function closeMenu() {
    setMenuFor(null);
    menuButton.current?.focus();
  }

  useEffect(() => {
    if (!open) {
      return;
    }
    if (window.matchMedia("(min-width: 768px)").matches) {
      return;
    }
    nav.current?.querySelector<HTMLElement>(".dock-link")?.focus();
    function onKey(event: KeyboardEvent) {
      if (event.key === "Escape") {
        closeMenu();
      }
    }
    document.addEventListener("keydown", onKey);
    const previous = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = previous;
    };
  }, [open]);

  return (
    <>
      <button
        ref={menuButton}
        className="dock-open"
        type="button"
        aria-expanded={open}
        aria-controls="app-dock"
        onClick={() => setMenuFor(location.pathname)}
      >
        <MenuIcon />
        Menu
      </button>
      {open ? (
        <button
          className="dock-backdrop"
          type="button"
          aria-label="Close menu"
          onClick={closeMenu}
        />
      ) : null}
      <nav ref={nav} id="app-dock" className={open ? "dock open" : "dock"} aria-label="Main">
        <p className="dock-brand">
          <BrandWordmark />
        </p>
        {primary.map((item) => (
          <DockLink key={item.id} item={item} />
        ))}
        <div className="dock-spacer" />
        {footer.map((item) => (
          <DockLink key={item.id} item={item} />
        ))}
      </nav>
    </>
  );
}
