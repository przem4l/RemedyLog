import { rulePasses, usePasswordPolicy } from "../auth/password";

export function PasswordRequirements({ password, id }: { password: string; id?: string }) {
  const policy = usePasswordPolicy();
  if (!policy) {
    return null;
  }

  return (
    <ul className="checks" id={id}>
      {policy.rules.map((rule) => {
        const ok = rulePasses(password, rule);
        return (
          <li key={rule.id} className={ok ? "ok" : undefined}>
            {rule.label}
            {ok ? <span className="visually-hidden"> (met)</span> : null}
          </li>
        );
      })}
    </ul>
  );
}
