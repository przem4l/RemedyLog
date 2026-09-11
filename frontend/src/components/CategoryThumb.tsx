function CategoryIcon({ category }: { category: string }) {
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

  if (category === "Hardware") {
    return (
      <svg {...common}>
        <rect x="4" y="6" width="16" height="10" rx="1" />
        <path d="M8 20h8" />
      </svg>
    );
  }
  if (category === "Software") {
    return (
      <svg {...common}>
        <rect x="4" y="5" width="16" height="14" rx="1" />
        <path d="M4 9h16" />
      </svg>
    );
  }
  if (category === "Network") {
    return (
      <svg {...common}>
        <circle cx="6" cy="12" r="2" />
        <circle cx="18" cy="6" r="2" />
        <circle cx="18" cy="18" r="2" />
        <path d="M8 12h8M16.2 7.6 8 12M16.2 16.4 8 12" />
      </svg>
    );
  }
  return (
    <svg {...common}>
      <circle cx="12" cy="12" r="7" />
    </svg>
  );
}

export function CategoryThumb({ category }: { category: string }) {
  return (
    <span className="ticket-thumb">
      <CategoryIcon category={category} />
    </span>
  );
}
