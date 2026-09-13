import { Link } from "react-router";

import { useAuth } from "../auth/AuthProvider";
import { settingsItems } from "../settings/nav";

export function SettingsPage() {
  const { user } = useAuth();
  const items = settingsItems(user?.role ?? "client");

  return (
    <main className="page page-app">
      <h1 className="brand">Settings</h1>
      <ul className="ticket-list">
        {items.map((item) => (
          <li key={item.id}>
            <Link to={item.to} className="ticket-row">
              <span className="ticket-copy">
                <span className="ticket-title">{item.label}</span>
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </main>
  );
}
