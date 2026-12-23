"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useQueryClient } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useState } from "react";
import { api, ApiError, errorMessage } from "@/lib/api";
import { homeFor } from "@/lib/session";
import { announceSessionChange } from "@/lib/session-change";
import type { MeResponse } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Alert } from "@/components/ui/display";
import { Field, Input, PasswordInput } from "@/components/ui/form";

const schema = z.object({
  email: z.string().trim().min(1, "Enter your email address.").email("Enter a valid email address."),
  password: z.string().min(1, "Enter your password."),
});
type Values = z.infer<typeof schema>;

export function LoginForm() {
  const router = useRouter();
  const params = useSearchParams();
  const qc = useQueryClient();
  const [error, setError] = useState<string | null>(null);
  const reason = params.get("reason");
  const notice = params.get("notice");

  const form = useForm<Values>({ resolver: zodResolver(schema), defaultValues: { email: "", password: "" } });

  const [challenge, setChallenge] = useState<string | null>(null);

  const finish = async () => {
    // Both successful login paths have new cookies before /me is fetched.
    announceSessionChange();
    qc.clear();
    const me = await api<MeResponse>("/me");
    qc.setQueryData(["me"], me);
    router.replace(homeFor(me, params.get("next")));
  };

  const onSubmit = form.handleSubmit(async (values) => {
    setError(null);
    try {
      const res = await api<{ mfaRequired?: boolean; challenge?: string }>("/auth/login", { method: "POST", body: values });
      if (res.mfaRequired && res.challenge) {
        form.setValue("password", "");
        setChallenge(res.challenge);
        return;
      }
      await finish();
    } catch (err) {
      setError(errorMessage(err));
      form.setValue("password", "");
      form.setFocus("password");
    }
  });

  const { errors, isSubmitting } = form.formState;

  if (challenge) {
    return (
      <CodeStep
        challenge={challenge}
        onDone={finish}
        onRestart={(message) => {
          setChallenge(null);
          setError(message);
        }}
      />
    );
  }

  return (
    <div className="space-y-7">
      <div className="space-y-2">
        <h1 className="text-2xl font-semibold tracking-tight">Sign in</h1>
        <p className="text-sm text-muted-foreground">Use your SPJ GROUP ERP work email and password.</p>
      </div>

      {reason === "expired" && !error && (
        <Alert tone="info" title="Your session has ended">Please sign in again to continue where you left off.</Alert>
      )}
      {notice === "password-reset" && !error && (
        <Alert tone="success" title="Password updated">Sign in with your new password.</Alert>
      )}
      {error && <Alert tone="error" title={error} />}

      <form onSubmit={onSubmit} className="space-y-5" noValidate>
        <Field label="Email" htmlFor="email" error={errors.email?.message}>
          <Input
            id="email"
            type="email"
            autoComplete="username"
            autoFocus
            placeholder="name@company.com"
            aria-invalid={!!errors.email}
            {...form.register("email")}
          />
        </Field>
        <Field
          label="Password"
          htmlFor="password"
          error={errors.password?.message}
          action={
            <Link href="/forgot-password" className="text-[0.8125rem] font-medium text-primary hover:underline">
              Forgot password?
            </Link>
          }
        >
          <PasswordInput id="password" autoComplete="current-password" aria-invalid={!!errors.password} {...form.register("password")} />
        </Field>
        <Button type="submit" size="lg" className="w-full" loading={isSubmitting}>
          Sign in
        </Button>
      </form>

      <p className="text-center text-[0.8125rem] text-muted-foreground">
        New here? Use the invitation link in your email to set your password.
      </p>
    </div>
  );
}

/** The second sign-in step: a code from the authenticator app, or a recovery code. */
function CodeStep({
  challenge,
  onDone,
  onRestart,
}: {
  challenge: string;
  onDone: () => Promise<void>;
  onRestart: (message: string | null) => void;
}) {
  const [code, setCode] = useState("");
  const [recovery, setRecovery] = useState(false);
  const [fieldError, setFieldError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setFieldError(null);
    const clean = code.replace(/[\s-]/g, "");
    if (!recovery && clean.length !== 6) {
      setFieldError("Enter the 6-digit code from your app.");
      return;
    }
    if (recovery && clean.length !== 10) {
      setFieldError("Enter one of your recovery codes, like abcde-fghjk.");
      return;
    }
    setBusy(true);
    try {
      await api("/auth/mfa/verify", { method: "POST", body: { challenge, code } });
      await onDone();
    } catch (err) {
      setCode("");
      if (err instanceof ApiError && err.code === "invalid_code") {
        setFieldError(recovery ? "That recovery code is not correct or was already used." : (err.fields?.code ?? err.message));
      } else if (err instanceof ApiError && (err.code === "challenge_expired" || err.code === "account_locked")) {
        onRestart(err.message);
      } else {
        setFieldError(errorMessage(err));
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-7">
      <div className="space-y-2">
        <h1 className="text-2xl font-semibold tracking-tight">Two-step sign-in</h1>
        <p className="text-sm text-muted-foreground">
          {recovery
            ? "Enter one of the recovery codes you saved. Each code works once."
            : "Open the authenticator app on your phone and enter the 6-digit code for SPJ_GROUP_DUET."}
        </p>
      </div>
      <form onSubmit={submit} className="space-y-5" noValidate>
        <Field label={recovery ? "Recovery code" : "Code"} htmlFor="mfa-code" error={fieldError ?? undefined}>
          <Input
            key={recovery ? "recovery" : "totp"}
            id="mfa-code"
            value={code}
            onChange={(e) => setCode(e.target.value)}
            inputMode={recovery ? "text" : "numeric"}
            autoComplete="one-time-code"
            autoFocus
            placeholder={recovery ? "abcde-fghjk" : "123 456"}
            className="font-mono tracking-[0.2em]"
            aria-invalid={!!fieldError}
          />
        </Field>
        <Button type="submit" size="lg" className="w-full" loading={busy}>
          Verify and sign in
        </Button>
      </form>
      <div className="flex items-center justify-between text-[0.8125rem]">
        <button
          type="button"
          className="font-medium text-primary hover:underline"
          onClick={() => {
            setRecovery((r) => !r);
            setCode("");
            setFieldError(null);
          }}
        >
          {recovery ? "Use a code from the app" : "Lost your phone? Use a recovery code"}
        </button>
        <button type="button" className="font-medium text-muted-foreground hover:text-foreground" onClick={() => onRestart(null)}>
          Back
        </button>
      </div>
    </div>
  );
}
