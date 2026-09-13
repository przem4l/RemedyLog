import { useEffect, useMemo, useState, type FormEvent } from "react";
import { Link } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { useConfirmAction } from "../components/useConfirmAction";
import { routingAssigneeLabel, routingAssignees, routingRuleCopy } from "../settings/routing";
import { subcategoriesFor, ticketCategoryNames } from "../tickets/catalog";
import type { RoutingRule, User } from "../types/api";

export function SettingsRoutingPage() {
  const { client } = useAuth();
  const [rules, setRules] = useState<RoutingRule[] | null>(null);
  const [users, setUsers] = useState<User[]>([]);
  const [category, setCategory] = useState(ticketCategoryNames[0]);
  const [subcategory, setSubcategory] = useState("");
  const [assignedTo, setAssignedTo] = useState("");
  const [error, setError] = useState("");
  const [flash, setFlash] = useState("");
  const [busy, setBusy] = useState(false);
  const { request, dialog } = useConfirmAction(busy);
  const assignees = useMemo(() => routingAssignees(users), [users]);
  const subs = useMemo(() => subcategoriesFor(category), [category]);

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setError("");
      setFlash("");
      setRules(null);
      try {
        const [nextRules, nextUsers] = await Promise.all([
          client.routingRules(),
          client.listUsers(),
        ]);
        if (cancelled) {
          return;
        }
        setRules(nextRules);
        setUsers(nextUsers);
        const staff = routingAssignees(nextUsers);
        setAssignedTo((current) => current || staff[0]?.id || "");
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof ApiError ? err.message : "Couldn't load routing.");
          setRules([]);
        }
      }
    }

    void load();
    return () => {
      cancelled = true;
    };
  }, [client]);

  function pickCategory(next: (typeof ticketCategoryNames)[number]) {
    setCategory(next);
    setSubcategory("");
  }

  async function create() {
    if (!assignedTo || busy) {
      return;
    }
    setBusy(true);
    setError("");
    setFlash("");
    try {
      const next = await client.createRoutingRule(
        category,
        assignedTo,
        subcategory.trim() ? subcategory : null,
      );
      setRules((prev) => [next, ...(prev ?? [])]);
      setFlash("Routing rule created.");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Couldn't create routing rule.");
    } finally {
      setBusy(false);
    }
  }

  function onSubmit(event: FormEvent) {
    event.preventDefault();
    request("create_routing", () => void create());
  }

  return (
    <main className="page page-app">
      <h1 className="brand">Routing</h1>
      <p className="muted">New tickets in a category go to this technician. Rules cannot be deleted.</p>
      {error ? <p className="error">{error}</p> : null}
      {flash ? <p className="muted">{flash}</p> : null}
      {rules === null && !error ? <p className="muted">Loading…</p> : null}
      {rules && rules.length === 0 && !error ? (
        <p className="muted">No routing rules yet.</p>
      ) : null}
      {rules && rules.length > 0 ? (
        <ul className="ticket-list">
          {rules.map((rule) => (
            <li key={rule.id}>
              <div className="ticket-row">
                <span className="ticket-copy">
                  <span className="ticket-title">{routingRuleCopy(rule)}</span>
                  <span className="ticket-meta">{routingAssigneeLabel(users, rule.assigned_to)}</span>
                </span>
              </div>
            </li>
          ))}
        </ul>
      ) : null}
      <form onSubmit={onSubmit}>
        <label className="field">
          <span>Category</span>
          <select
            value={category}
            onChange={(event) => pickCategory(event.target.value as (typeof ticketCategoryNames)[number])}
          >
            {ticketCategoryNames.map((name) => (
              <option key={name} value={name}>
                {name}
              </option>
            ))}
          </select>
        </label>
        <label className="field">
          <span>Subcategory</span>
          <select
            value={subcategory}
            onChange={(event) => setSubcategory(event.target.value)}
            disabled={subs.length === 0}
          >
            <option value="">Any</option>
            {subs.map((name) => (
              <option key={name} value={name}>
                {name}
              </option>
            ))}
          </select>
        </label>
        <label className="field">
          <span>Assignee</span>
          <select
            value={assignedTo}
            onChange={(event) => setAssignedTo(event.target.value)}
            required
          >
            {assignees.map((user) => (
              <option key={user.id} value={user.id}>
                {user.email}
              </option>
            ))}
          </select>
        </label>
        <button className="pill" type="submit" disabled={busy || !assignedTo}>
          Create
        </button>
      </form>
      <p className="meta">
        <Link className="link" to="/settings">
          Back to settings
        </Link>
      </p>
      {dialog}
    </main>
  );
}
