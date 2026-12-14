import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";

import { ApiError } from "../api/client";
import { useAuth } from "../auth/AuthProvider";
import { Select } from "../components/Select";
import { SettingsActions } from "../components/SettingsActions";
import { focusFirstField } from "../components/focus";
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
import { userPickerOptions } from "../users/display";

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
  const [createOpen, setCreateOpen] = useState(false);
  const [searchEmail, setSearchEmail] = useState("");
  const [searchCategory, setSearchCategory] = useState("");
  const [searchSubcategory, setSearchSubcategory] = useState("");
  const [roleFilter, setRoleFilter] = useState<UserRoleFilter>("all");
  const { request, dialog } = useConfirmAction(busy);
  const formRef = useRef<HTMLFormElement>(null);
  const openRef = useRef<HTMLButtonElement>(null);
  const wasOpen = useRef(false);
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

  useEffect(() => {
    if (createOpen) {
      focusFirstField(formRef.current);
    } else if (wasOpen.current) {
      openRef.current?.focus();
    }
    wasOpen.current = createOpen;
  }, [createOpen]);

  function pickCategory(next: (typeof ticketCategoryNames)[number]) {
    setCategory(next);
    setSubcategory("");
  }

  function pickSearchCategory(next: string) {
    setSearchCategory(next);
    setSearchSubcategory("");
  }

  function closeCreate() {
    setCreateOpen(false);
    setCategory(ticketCategoryNames[0]);
    setSubcategory("");
    setAssignedTo("");
    setError("");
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
      closeCreate();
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
      <div className="page-head">
        <div>
          <h1 className="queue-title">Routing</h1>
          {rules ? <p className="muted">{rules.length} rules</p> : null}
        </div>
        {!createOpen ? (
          <button
            ref={openRef}
            className="pill ticket-create-submit"
            type="button"
            onClick={() => {
              setError("");
              setFlash("");
              setCreateOpen(true);
            }}
          >
            Create rule
          </button>
        ) : null}
      </div>
      <p className="muted">
        Delete removes the rule; new tickets in that category go to the inbox.
      </p>
      {error ? (
        <p className="error" role="alert">
          {error}
        </p>
      ) : null}
      {flash ? (
        <p className="muted" role="status">
          {flash}
        </p>
      ) : null}
      {createOpen ? (
        <section className="user-create">
          <h2 className="ticket-section">Create rule</h2>
          <form ref={formRef} className="handover-form ticket-panel" onSubmit={onSubmit}>
            <label className="field">
              <span>Category</span>
              <Select
                label="Category"
                value={category}
                onChange={(next) => pickCategory(next as (typeof ticketCategoryNames)[number])}
                options={ticketCategoryNames.map((name) => ({ value: name, label: name }))}
              />
            </label>
            <label className="field">
              <span>Subcategory</span>
              <Select
                label="Subcategory"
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
                label="Assignee"
                value={assignedTo}
                onChange={setAssignedTo}
                options={userPickerOptions(assignees)}
              />
            </label>
            <div className="settings-actions">
              <button
                className="pill ticket-create-submit"
                type="submit"
                disabled={busy || !assignedTo}
              >
                Create
              </button>
              <button
                className="pill pill-inline"
                type="button"
                disabled={busy}
                onClick={closeCreate}
              >
                Cancel
              </button>
            </div>
          </form>
        </section>
      ) : null}
      <section>
        {rules === null && !listError ? (
          <p className="muted" role="status">
            Loading…
          </p>
        ) : null}
        {listError ? (
          <p className="error" role="alert">
            {listError}
          </p>
        ) : null}
        {rules ? (
          <>
            <div className="users-toolbar">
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
                  <span>Search by e-mail</span>
                  <input
                    type="search"
                    value={searchEmail}
                    onChange={(event) => setSearchEmail(event.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                  />
                </label>
                <label className="field">
                  <span>Search by category</span>
                  <Select
                    label="Search by category"
                    value={searchCategory}
                    onChange={pickSearchCategory}
                    options={[
                      { value: "", label: "All" },
                      ...ticketCategoryNames.map((name) => ({ value: name, label: name })),
                    ]}
                  />
                </label>
                <label className="field">
                  <span>Search by subcategory</span>
                  <Select
                    label="Search by subcategory"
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
            </div>
            {rules.length === 0 && !listError ? (
              <p className="section-empty muted">No routing rules yet.</p>
            ) : null}
            {rules.length > 0 && visible.length === 0 ? (
              <p className="section-empty muted">No routing rules match these filters.</p>
            ) : null}
            {visible.length > 0 ? (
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
            ) : null}
          </>
        ) : null}
      </section>
      <SettingsActions />
      {dialog}
    </main>
  );
}
