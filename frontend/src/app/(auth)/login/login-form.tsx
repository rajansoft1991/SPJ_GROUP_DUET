"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useQueryClient } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useState } from "react";
import { api, errorMessage } from "@/lib/api";
import { homeFor } from "@/lib/session";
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

  const onSubmit = form.handleSubmit(async (values) => {
    setError(null);
    try {
      await api("/auth/login", { method: "POST", body: values });
      const me = await api<MeResponse>("/me");
      qc.setQueryData(["me"], me);
      router.replace(homeFor(me, params.get("next")));
    } catch (err) {
      setError(errorMessage(err));
      form.setValue("password", "");
      form.setFocus("password");
    }
  });

  const { errors, isSubmitting } = form.formState;

  return (
    <div className="space-y-7">
      <div className="space-y-2">
        <h1 className="text-2xl font-semibold tracking-tight">Sign in</h1>
        <p className="text-sm text-muted-foreground">Use your SPJ ERP work email and password.</p>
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
