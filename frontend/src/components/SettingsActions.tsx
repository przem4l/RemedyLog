import { Link } from "react-router";
import type { ReactNode } from "react";

export function SettingsActions({
  children,
  backTo = "/settings",
  backLabel = "Back to settings",
}: {
  children?: ReactNode;
  backTo?: string;
  backLabel?: string;
}) {
  return (
    <div className="settings-actions">
      {children}
      <Link className="link" to={backTo}>
        {backLabel}
      </Link>
    </div>
  );
}
