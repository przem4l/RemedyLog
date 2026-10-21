import { useEffect, useState } from "react";

import { ApiError } from "../api/client";
import type { PasswordPolicy, PasswordPolicyRule } from "../types/api";
import { useAuth } from "./AuthProvider";

/** Shown only when the form rejects locally. The API 400 body is still the source of truth. */
export const passwordRequirementsMessage = "New password does not meet the requirements.";

export function rulePasses(password: string, rule: PasswordPolicyRule): boolean {
  if (rule.min_length) {
    return password.length >= rule.min_length;
  }
  if (!rule.pattern) {
    return true;
  }
  try {
    return new RegExp(rule.pattern).test(password);
  } catch {
    return false;
  }
}

export function isPasswordValid(password: string, policy: PasswordPolicy | null): boolean {
  if (!policy) {
    return true;
  }
  return policy.rules.every((rule) => rulePasses(password, rule));
}

export function usePasswordPolicy(): PasswordPolicy | null {
  const { client } = useAuth();
  const [policy, setPolicy] = useState<PasswordPolicy | null>(null);

  useEffect(() => {
    let cancelled = false;
    void client
      .passwordPolicy()
      .then((next) => {
        if (!cancelled) {
          setPolicy(next);
        }
      })
      .catch(() => {
        if (!cancelled) {
          setPolicy(null);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [client]);

  return policy;
}

export function passwordUpdateError(err: unknown): string {
  if (err instanceof ApiError && err.status === 429) {
    return "Wait a moment, then try again.";
  }
  if (err instanceof ApiError) {
    return err.message;
  }
  return "Something went wrong.";
}
