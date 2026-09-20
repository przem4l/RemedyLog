import { ApiError } from "../api/client";

export type PasswordChecks = {
  minLength: boolean;
  uppercase: boolean;
  number: boolean;
  special: boolean;
};

export function passwordChecks(password: string): PasswordChecks {
  let uppercase = false;
  let number = false;
  let special = false;

  for (const char of password) {
    const code = char.codePointAt(0) ?? 0;
    if (code >= 65 && code <= 90) {
      uppercase = true;
    } else if (code >= 48 && code <= 57) {
      number = true;
    } else if (
      (code >= 33 && code <= 47) ||
      (code >= 58 && code <= 64) ||
      (code >= 91 && code <= 96) ||
      (code >= 123 && code <= 126)
    ) {
      special = true;
    }
  }

  return {
    minLength: password.length >= 8,
    uppercase,
    number,
    special,
  };
}

export function isPasswordValid(password: string): boolean {
  const checks = passwordChecks(password);
  return checks.minLength && checks.uppercase && checks.number && checks.special;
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
