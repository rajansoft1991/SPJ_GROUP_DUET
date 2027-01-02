"use client";

import { Check, Eye, EyeOff, X } from "lucide-react";
import { useState } from "react";
import { passwordRules, passwordStrength } from "@/lib/password-policy";
import { cn } from "@/lib/utils";

export function Input({ className, ...props }: React.ComponentProps<"input">) {
  return (
    <input
      className={cn(
        "flex h-10 w-full min-w-0 rounded-md border border-input bg-card px-3 text-sm shadow-xs transition-[color,box-shadow]",
        "placeholder:text-muted-foreground/70 disabled:cursor-not-allowed disabled:bg-muted disabled:text-muted-foreground disabled:opacity-50",
        "focus-visible:border-primary focus-visible:outline-none focus-visible:ring-3 focus-visible:ring-primary/20",
        "aria-invalid:border-destructive aria-invalid:ring-destructive/20",
        className,
      )}
      {...props}
    />
  );
}

export function Label({ className, ...props }: React.ComponentProps<"label">) {
  return <label className={cn("text-sm font-medium leading-none text-foreground", className)} {...props} />;
}

export function Field({
  label,
  htmlFor,
  error,
  hint,
  action,
  children,
}: {
  label: string;
  htmlFor: string;
  error?: string;
  hint?: React.ReactNode;
  action?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between gap-2">
        <Label htmlFor={htmlFor}>{label}</Label>
        {action}
      </div>
      {children}
      {error ? (
        <p id={`${htmlFor}-error`} className="text-[0.8125rem] text-destructive" role="alert">
          {error}
        </p>
      ) : hint ? (
        <p id={`${htmlFor}-hint`} className="text-[0.8125rem] text-muted-foreground">{hint}</p>
      ) : null}
    </div>
  );
}

export function PasswordInput({ className, ...props }: React.ComponentProps<"input">) {
  const [show, setShow] = useState(false);
  return (
    <div className="relative">
      <Input type={show ? "text" : "password"} className={cn("pr-10", className)} {...props} />
      <button
        type="button"
        onClick={() => setShow((s) => !s)}
        className="absolute inset-y-0 right-0 flex w-10 items-center justify-center rounded-r-md text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary"
        aria-label={show ? "Hide password" : "Show password"}
        aria-controls={props.id}
        disabled={props.disabled}
      >
        {show ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
      </button>
    </div>
  );
}

const strengthLabel = ["", "Weak", "Fair", "Good", "Strong"];
const strengthColor = ["bg-border", "bg-destructive", "bg-warning", "bg-primary", "bg-success"];

/** Live password policy checklist with a strength meter. */
export function PasswordChecklist({ password, email }: { password: string; email?: string }) {
  const rules = passwordRules(password, email);
  const score = passwordStrength(password, email);
  return (
    <div className="space-y-3 rounded-md border bg-muted/50 p-3">
      <div className="flex items-center gap-3">
        <div className="flex flex-1 gap-1">
          {[1, 2, 3, 4].map((i) => (
            <span
              key={i}
              className={cn("h-1.5 flex-1 rounded-full transition-colors", i <= score ? strengthColor[score] : "bg-border")}
            />
          ))}
        </div>
        <span className="w-12 text-right text-xs font-medium text-muted-foreground">{strengthLabel[score]}</span>
      </div>
      <ul className="grid gap-1.5 sm:grid-cols-2">
        {rules.map((r) => (
          <li key={r.id} className={cn("flex items-center gap-2 text-[0.8125rem]", r.ok ? "text-foreground" : "text-muted-foreground")}>
            <span
              className={cn(
                "flex size-4 items-center justify-center rounded-full",
                r.ok ? "bg-success text-white" : "bg-border text-muted-foreground",
              )}
            >
              {r.ok ? <Check className="size-3" strokeWidth={3} /> : <X className="size-2.5" strokeWidth={3} />}
            </span>
            {r.label}
          </li>
        ))}
      </ul>
    </div>
  );
}
