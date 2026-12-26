// Identity-code rules of CODE-LOCK-01 (B04), the same as the server's internal/codes package.
// A code is checked only when it is created; afterwards it is locked. The server always decides:
// this check only helps people see a problem before they press Add.
import { useQuery } from "@tanstack/react-query";
import { useContext, useEffect, useState } from "react";

import { api } from "@/lib/api";
import { CompanyContext } from "@/components/shell/context";

export type CodeLevel =
  | "group"
  | "category"
  | "subCategory"
  | "type"
  | "company"
  | "branch";

export const CODE_FOUR = "Enter exactly 4 letters or digits, e.g. AB12.";
export const CODE_GROUP =
  "Enter exactly 4 characters starting with a letter. Use letters, digits or underscores, e.g. GRP1.";
export const CODE_NODE =
  "Enter 5 to 30 characters starting with a letter. Use letters, digits or underscores.";
export const CODE_DUPLICATE =
  "This code is already in use. Enter a different code.";
export const CODE_LOCKED = "Code is locked after creation.";

const alnum = /^[A-Za-z0-9]+$/;
const wordFirst = /^[A-Za-z][A-Za-z0-9_]*$/;

/** The short help under a code field when adding. */
export function codeHint(level: CodeLevel): string {
  if (level === "company" || level === "branch") return CODE_FOUR;
  if (level === "group") return CODE_GROUP;
  return CODE_NODE;
}

/**
 * Checks a new code: trims it, checks the allowed characters, uppercases it and checks its length.
 * Nothing is cut, padded or replaced. Returns the code as it will be saved, or the field message.
 */
export function checkCode(
  level: CodeLevel,
  raw: string,
): { code: string; message: string } {
  const v = raw.trim();
  switch (level) {
    case "company":
    case "branch":
      return alnum.test(v) && v.length === 4
        ? { code: v.toUpperCase(), message: "" }
        : { code: "", message: CODE_FOUR };
    case "group":
      return wordFirst.test(v) && v.length === 4
        ? { code: v.toUpperCase(), message: "" }
        : { code: "", message: CODE_GROUP };
    default:
      return wordFirst.test(v) && v.length >= 5 && v.length <= 30
        ? { code: v.toUpperCase(), message: "" }
        : { code: "", message: CODE_NODE };
  }
}

type Answer = { available: boolean; code?: string; message?: string };

/**
 * Asks the server whether a new code is free, a short pause after typing stops or at once when the
 * field loses focus (flush). Only the answer for the code now in the field is used, so a slow answer
 * for an earlier value never shows. path is the admin endpoint with its query, without the code;
 * null turns the check off (for example on Edit, where the code is locked).
 */
export function useCodeCheck(
  level: CodeLevel,
  raw: string,
  path: string | null,
  delay = 400,
) {
  // Outside the app shell (a form shown alone) there is no company to ask, and the server decides on Add.
  const companyId = useContext(CompanyContext)?.companyId ?? null;
  const local = checkCode(level, raw);
  const [settled, setSettled] = useState(local.code);
  const [touched, setTouched] = useState(false);
  // The field value at the last submit: a server message about the code applies only while the
  // field still holds that value, so a corrected code never shows the old refusal.
  const [sent, setSent] = useState<string | null>(null);
  useEffect(() => {
    const t = window.setTimeout(() => setSettled(local.code), delay);
    return () => window.clearTimeout(t);
  }, [local.code, delay]);
  const sep = path?.includes("?") ? "&" : "?";
  const q = useQuery({
    queryKey: ["admin", companyId, "code-available", path, settled],
    queryFn: ({ signal }) =>
      api<Answer>(
        `/c/${companyId}/admin/${path}${sep}code=${encodeURIComponent(settled)}`,
        { signal },
      ),
    enabled:
      companyId !== null &&
      path !== null &&
      settled !== "" &&
      settled === local.code,
    staleTime: 5_000,
    retry: false,
  });
  // Ignore an answer that is not for the code now in the field.
  const answer =
    q.data &&
    settled === local.code &&
    (q.data.code ?? local.code) === local.code
      ? q.data
      : undefined;
  let message = "";
  if (raw.trim() !== "" && local.message && touched) message = local.message;
  else if (answer && !answer.available)
    message = answer.message ?? CODE_DUPLICATE;
  return {
    /** The field message to show, or "" when there is none yet. */
    message,
    /** True once the server said this exact code is free. */
    available: !!answer?.available,
    /** Call on blur: shows a format message and checks the code at once. */
    flush: () => {
      setTouched(true);
      setSettled(local.code);
    },
    /**
     * The message for the code field: the server's refusal of the last submit while the field still
     * holds what was sent, otherwise this check's own message. undefined when there is none.
     */
    error: (server?: string) =>
      (server && sent === raw ? server : message) || undefined,
    /**
     * Call when the form is submitted, by button or Enter: records what was sent and shows a format
     * message at once. Returns false when the code cannot be a new code, so nothing is sent.
     */
    submit: () => {
      setTouched(true);
      setSettled(local.code);
      setSent(raw);
      return local.message === "";
    },
  };
}
