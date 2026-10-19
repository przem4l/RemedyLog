import { useEffect, useMemo, useState, type FormEvent } from "react";
import { Link } from "react-router";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { Select } from "../components/Select";
import { useConfirmAction } from "../components/useConfirmAction";
import { formatRole } from "../rbac";
import {
  filterRoutingRules,
  routingAssigneeLabel,
  routingAssignees,
  routingRuleCopy,
} from "../settings/routing";
import { userRoles, type UserRoleFilter } from "../settings/users";
import { subcategoriesFor, ticketCategoryNames } from "../tickets/catalog";
import type { RoutingRule, User } from "../types/api";

export function SettingsRoutingPage() {
  const { client } = useAuth();
  const [rules, setRules] = useState<RoutingRule[] | null>(null);
  const [users, setUsers] = useState<User[]>([]);
  const [category, setCategory] = useState(ticketCategoryNames[0]);
  const [subcategory, setSubcategory] = useState("");
  const [assignedTo, setAssignedTo] = useState("");
  const [listError, setListError] = useState("");
  const [error, setError] = useState("");
  const [flash, setFlash] = useState("");
  const [busy, setBusy] = useState(false);
  const [searchEmail, setSearchEmail] = useState("");
  const [searchCategory, setSearchCategory] = useState("");
  const [searchSubcategory, setSearchSubcategory] = useState("");
  const [roleFilter, setRoleFilter] = useState<UserRoleFilter>("all");
  const { request, dialog } = useConfirmAction(busy);
  const assignees = useMemo(() => routingAssignees(users), [users]);
  const subs = useMemo(() => subcategoriesFor(category), [category]);
  const searchSubs = useMemo(() => subcategoriesFor(searchCategory), [searchCategory]);
  const visible = rules
    ? filterRoutingRules(rules, users, searchEmail, searchCategory, searchSubcategory, roleFilter)
    : [];

  useEffect(() => {
    let cancelled = false;

    async function load() {
      setListError("");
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
          setListError(err instanceof ApiError ? err.message : "Couldn't load routing.");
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

  function pickSearchCategory(next: string) {
    setSearchCategory(next);
    setSearchSubcategory("");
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

  async function remove(id: string) {
    if (busy) {
      return;
    }
    setBusy(true);
    setError("");
    setFlash("");
    try {
      await client.deleteRoutingRule(id);
      setRules((prev) => (prev ?? []).filter((item) => item.id !== id));
      setFlash("Routing rule deleted.");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Couldn't delete routing rule.");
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
      <h1 className="queue-title">Routing</h1>
      <p className="muted">
        Delete removes the rule; new tickets in that category go to the inbox.
      </p>
      {error ? <p className="error">{error}</p> : null}
      {flash ? <p className="muted">{flash}</p> : null}
      <section>
        {rules === null && !listError ? <p className="muted">Loading…</p> : null}
        {listError ? <p className="error">{listError}</p> : null}
        {rules && rules.length === 0 && !listError ? (
          <p className="queue-empty muted">No routing rules yet.</p>
        ) : null}
        {rules && rules.length > 0 ? (
          <details className="fold settings-fold" open>
            <summary>Routing list · Total: {rules.length}</summary>
            <div className="fold-body">
              <div className="chip-row" aria-label="Role">
                <button
                  type="button"
                  aria-pressed={roleFilter === "all"}
                  className={roleFilter === "all" ? "chip active" : "chip"}
                  onClick={() => setRoleFilter("all")}
                >
                  All
                </button>
                {userRoles.map((name) => (
                  <button
                    key={name}
                    type="button"
                    aria-pressed={roleFilter === name}
                    className={roleFilter === name ? "chip active" : "chip"}
                    onClick={() => setRoleFilter(name)}
                  >
                    {formatRole(name)}
                  </button>
                ))}
              </div>
              <div className="user-filters">
                <label className="field">
                  <span>Search by e-mail:</span>
                  <input
                    type="search"
                    value={searchEmail}
                    onChange={(event) => setSearchEmail(event.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                  />
                </label>
                <label className="field">
                  <span>Search by category:</span>
                  <Select
                    value={searchCategory}
                    onChange={pickSearchCategory}
                    options={[
                      { value: "", label: "All" },
                      ...ticketCategoryNames.map((name) => ({ value: name, label: name })),
                    ]}
                  />
                </label>
                <label className="field">
                  <span>Search by subcategory:</span>
                  <Select
                    value={searchSubcategory}
                    onChange={setSearchSubcategory}
                    disabled={searchSubs.length === 0}
                    options={[
                      { value: "", label: "All" },
                      ...searchSubs.map((name) => ({ value: name, label: name })),
                    ]}
                  />
                </label>
              </div>
              {visible.length === 0 ? (
                <p className="queue-empty muted">No routing rules match these filters.</p>
              ) : (
                <ul className="ticket-list">
                  {visible.map((rule) => (
                    <li key={rule.id}>
                      <div className="ticket-row">
                        <span className="ticket-copy">
                          <span className="ticket-title">{routingRuleCopy(rule)}</span>
                          <span className="ticket-meta">
                            {routingAssigneeLabel(users, rule.assigned_to)}
                          </span>
                        </span>
                        <button
                          className="pill pill-inline"
                          type="button"
                          disabled={busy}
                          onClick={() => request("delete_routing", () => void remove(rule.id))}
                        >
                          Delete
                        </button>
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </details>
        ) : null}
      </section>
      <section className="user-create">
        <h2 className="ticket-section">Create rule</h2>
        <form className="handover-form ticket-panel" onSubmit={onSubmit}>
          <label className="field">
            <span>Category</span>
            <Select
              value={category}
              onChange={(next) => pickCategory(next as (typeof ticketCategoryNames)[number])}
              options={ticketCategoryNames.map((name) => ({ value: name, label: name }))}
            />
          </label>
          <label className="field">
            <span>Subcategory</span>
            <Select
              value={subcategory}
              onChange={setSubcategory}
              disabled={subs.length === 0}
              options={[
                { value: "", label: "Any" },
                ...subs.map((name) => ({ value: name, label: name })),
              ]}
            />
          </label>
          <label className="field">
            <span>Assignee</span>
            <Select
              value={assignedTo}
              onChange={setAssignedTo}
              options={assignees.map((user) => ({ value: user.id, label: user.email }))}
            />
          </label>
          <button
            className="pill ticket-create-submit"
            type="submit"
            disabled={busy || !assignedTo}
          >
            Create
          </button>
        </form>
      </section>
      <p className="meta">
        <Link className="link" to="/settings">
          Back to settings
        </Link>
      </p>
      {dialog}
    </main>
  );
}
