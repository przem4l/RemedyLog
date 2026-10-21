import { rulePasses, usePasswordPolicy } from "../auth/password";

export function PasswordRequirements({ password }: { password: string }) {
  const policy = usePasswordPolicy();
  if (!policy) {
    return null;
  }

  return (
    <ul className="checks">
      {policy.rules.map((rule) => (
        <li key={rule.id} className={rulePasses(password, rule) ? "ok" : undefined}>
          {rule.label}
        </li>
      ))}
    </ul>
  );
}
