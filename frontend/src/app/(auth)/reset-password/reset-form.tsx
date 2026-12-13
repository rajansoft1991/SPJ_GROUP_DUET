"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { CircleCheck, LinkIcon } from "lucide-react";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useState } from "react";
import { api, ApiError, errorMessage } from "@/lib/api";
import { passwordOk } from "@/lib/password-policy";
import { Button, buttonClass } from "@/components/ui/button";
import { Alert, Skeleton } from "@/components/ui/display";
import { Field, PasswordChecklist, PasswordInput } from "@/components/ui/form";

const schema = z
  .object({ password: z.string().min(1, "Choose a password."), confirm: z.string().min(1, "Type the password again.") })
  .refine((v) => v.password === v.confirm, { path: ["confirm"], message: "The passwords do not match." });
type Values = z.infer<typeof schema>;

export function ResetPasswordForm() {
  const token = useSearchParams().get("token") ?? "";
  const [done, setDone] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const check = useQuery({
    queryKey: ["reset-token", token],
    queryFn: () => api<{ purpose: "reset" | "invite"; email: string }>("/auth/reset-password/verify", { method: "POST", body: { token } }),
    enabled: !!token,
    retry: false,
  });

  const form = useForm<Values>({ resolver: zodResolver(schema), defaultValues: { password: "", confirm: "" } });
  const pw = useWatch({ control: form.control, name: "password" });
  const { errors, isSubmitting } = form.formState;
  const invite = check.data?.purpose === "invite";

  const onSubmit = form.handleSubmit(async (v) => {
    setError(null);
    if (!passwordOk(v.password)) {
      form.setError("password", { message: "The password does not meet every rule below." });
      return;
    }
    try {
      await api("/auth/reset-password", { method: "POST", body: { token, password: v.password } });
      setDone(true);
    } catch (err) {
      if (err instanceof ApiError && err.fields?.password) form.setError("password", { message: err.fields.password });
      else setError(errorMessage(err));
    }
  });

  if (!token || check.isError) {
    return (
      <div className="space-y-6 text-center">
        <span className="mx-auto flex size-12 items-center justify-center rounded-full bg-destructive/10 text-destructive">
          <LinkIcon className="size-6" />
        </span>
        <div className="space-y-2">
          <h1 className="text-2xl font-semibold tracking-tight">This link does not work</h1>
          <p className="text-sm text-muted-foreground">
            {check.error ? errorMessage(check.error) : "The link is incomplete."} Links work once, for 30 minutes (invitations for 72 hours).
          </p>
        </div>
        <Link href="/forgot-password" className={buttonClass("primary", "lg", "w-full")}>
          Request a new link
        </Link>
        <Link href="/login" className="block text-sm font-medium text-muted-foreground hover:text-foreground">
          Back to sign in
        </Link>
      </div>
    );
  }

  if (check.isPending) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-56" />
        <Skeleton className="h-4 w-72" />
        <Skeleton className="h-10" />
        <Skeleton className="h-10" />
      </div>
    );
  }

  if (done) {
    return (
      <div className="space-y-6 text-center">
        <span className="mx-auto flex size-12 items-center justify-center rounded-full bg-success/12 text-success">
          <CircleCheck className="size-6" />
        </span>
        <div className="space-y-2">
          <h1 className="text-2xl font-semibold tracking-tight">{invite ? "Your password is set" : "Password changed"}</h1>
          <p className="text-sm text-muted-foreground">
            {invite ? "You can now sign in to SPJ GROUP ERP." : "For your security, every device was signed out. Sign in with your new password."}
          </p>
        </div>
        <Link href="/login?notice=password-reset" className={buttonClass("primary", "lg", "w-full")}>
          Sign in
        </Link>
      </div>
    );
  }

  return (
    <div className="space-y-7">
      <div className="space-y-2">
        <h1 className="text-2xl font-semibold tracking-tight">{invite ? "Welcome to SPJ GROUP ERP" : "Choose a new password"}</h1>
        <p className="text-sm text-muted-foreground">
          {invite ? "Set a password for " : "For the account "}
          <span className="font-medium text-foreground">{check.data.email}</span>.
        </p>
      </div>
      {error && <Alert tone="error" title={error} />}
      <form onSubmit={onSubmit} className="space-y-5" noValidate>
        <Field label="New password" htmlFor="password" error={errors.password?.message}>
          <PasswordInput id="password" autoComplete="new-password" autoFocus aria-invalid={!!errors.password} {...form.register("password")} />
        </Field>
        <PasswordChecklist password={pw} email={check.data.email} />
        <Field label="Confirm password" htmlFor="confirm" error={errors.confirm?.message}>
          <PasswordInput id="confirm" autoComplete="new-password" aria-invalid={!!errors.confirm} {...form.register("confirm")} />
        </Field>
        <Button type="submit" size="lg" className="w-full" loading={isSubmitting}>
          {invite ? "Set password" : "Change password"}
        </Button>
      </form>
    </div>
  );
}
