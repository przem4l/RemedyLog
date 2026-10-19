import { useEffect, useState } from "react";
import { Link } from "react-router";

import { useAuth } from "../auth/AuthProvider";
import { can } from "../rbac";
import {
  countHubLine,
  hoursHubLine,
  hubLoadError,
  limitsHubLine,
  slaHubLine,
} from "../settings/hub";
import { settingsItems } from "../settings/nav";

export function SettingsPage() {
  const { user, client } = useAuth();
  const role = user?.role ?? "client";
  const items = settingsItems(role);
  const admin = can(role, "admin");
  const [lines, setLines] = useState<Record<string, string>>({});

  useEffect(() => {
    let cancelled = false;

    function setLine(id: string, line: string) {
      if (!cancelled) {
        setLines((prev) => ({ ...prev, [id]: line }));
      }
    }

    async function fill<T>(id: string, load: () => Promise<T>, format: (value: T) => string) {
      try {
        setLine(id, format(await load()));
      } catch {
        setLine(id, hubLoadError);
      }
    }

    void fill("sla", () => client.slaSettings(), slaHubLine);
    void fill("hours", () => client.globalSettings(), hoursHubLine);
    void fill(
      "routing",
      () => client.routingRules(),
      (rules) => countHubLine(rules.length, "rules"),
    );
    void fill("limits", () => client.roleLimits(), limitsHubLine);
    if (admin) {
      void fill(
        "vip",
        () => client.vipRoutings(),
        (routes) => countHubLine(routes.length, "mappings"),
      );
      void fill(
        "users",
        () => client.listUsers(),
        (users) => countHubLine(users.length, "accounts"),
      );
    }

    return () => {
      cancelled = true;
    };
  }, [admin, client]);

  return (
    <main className="page page-app">
      <h1 className="queue-title">Settings</h1>
      <ul className="ticket-list settings-hub">
        {items.map((item) => (
          <li key={item.id}>
            <Link to={item.to} className="ticket-row">
              <span className="ticket-copy">
                <span className="ticket-title">{item.label}</span>
                {lines[item.id] ? <span className="ticket-meta">{lines[item.id]}</span> : null}
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </main>
  );
}
