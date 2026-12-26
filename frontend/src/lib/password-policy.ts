/** Mirrors the API's password policy (backend/internal/auth/password.go) for the live checklist. */
export const MIN_PASSWORD_LENGTH = 10;

export type Rule = { id: string; label: string; ok: boolean };

export function passwordRules(pw: string, email?: string): Rule[] {
  const local = (email ?? "").toLowerCase().split("@")[0] ?? "";
  const lower = pw.toLowerCase();
  const rules: Rule[] = [
    {
      id: "length",
      label: `At least ${MIN_PASSWORD_LENGTH} characters`,
      ok: [...pw].length >= MIN_PASSWORD_LENGTH,
    },
    {
      id: "case",
      label: "Upper and lower case letters",
      ok: /\p{Lu}/u.test(pw) && /\p{Ll}/u.test(pw),
    },
    { id: "digit", label: "A number", ok: /\p{Nd}/u.test(pw) },
    {
      id: "symbol",
      label: "A symbol, such as ! @ # or $",
      ok: /[\p{P}\p{S} ]/u.test(pw),
    },
  ];
  // Only checkable when the full email is known (the reset page sees a masked one).
  if (email && !email.includes("*")) {
    rules.push({
      id: "email",
      label: "Does not contain your email name",
      ok: pw.length > 0 && !(local.length >= 3 && lower.includes(local)),
    });
  }
  return rules;
}

export function passwordOk(pw: string, email?: string) {
  return passwordRules(pw, email).every((r) => r.ok);
}

/** 0–4 strength score for the meter. */
export function passwordStrength(pw: string, email?: string) {
  if (!pw) return 0;
  const passed = passwordRules(pw, email).filter((r) => r.ok).length;
  const bonus = [...pw].length >= 14 ? 1 : 0;
  return Math.min(4, Math.max(1, passed - 1 + bonus));
}
