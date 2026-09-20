import { passwordChecks } from "../auth/password";

export function PasswordRequirements({ password }: { password: string }) {
  const checks = passwordChecks(password);
  return (
    <ul className="checks">
      <li className={checks.minLength ? "ok" : undefined}>At least 8 characters</li>
      <li className={checks.uppercase ? "ok" : undefined}>One uppercase letter</li>
      <li className={checks.number ? "ok" : undefined}>One number</li>
      <li className={checks.special ? "ok" : undefined}>One special character</li>
    </ul>
  );
}
