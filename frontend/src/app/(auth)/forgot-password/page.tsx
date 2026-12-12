"use client";

import Link from "next/link";
import { ArrowLeft, MailCheck } from "lucide-react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useState } from "react";
import { api, errorMessage } from "@/lib/api";
import { Button, buttonClass } from "@/components/ui/button";
import { Alert } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";

const schema = z.object({
  email: z.string().trim().min(1, "Enter your email address.").email("Enter a valid email address."),
});
type Values = z.infer<typeof schema>;

export default function ForgotPasswordPage() {
  const [sent, setSent] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const form = useForm<Values>({ resolver: zodResolver(schema), defaultValues: { email: "" } });

  const onSubmit = form.handleSubmit(async (values) => {
    setError(null);
    try {
      const res = await api<{ message: string }>("/auth/forgot-password", { method: "POST", body: values });
      setSent(res.message);
    } catch (err) {
      setError(errorMessage(err));
    }
  });

  if (sent) {
    return (
      <div className="space-y-6 text-center">
        <span className="mx-auto flex size-12 items-center justify-center rounded-full bg-primary/10 text-primary">
          <MailCheck className="size-6" />
        </span>
        <div className="space-y-2">
          <h1 className="text-2xl font-semibold tracking-tight">Check your email</h1>
          <p className="text-sm text-muted-foreground">{sent}</p>
        </div>
        <p className="text-[0.8125rem] text-muted-foreground">
          No email after a few minutes? Check your spam folder, or{" "}
          <button type="button" className="font-medium text-primary hover:underline" onClick={() => setSent(null)}>
            try again
          </button>
          .
        </p>
        <Link href="/login" className={buttonClass("outline", "lg", "w-full")}>
          <ArrowLeft />
          Back to sign in
        </Link>
      </div>
    );
  }

  const { errors, isSubmitting } = form.formState;
  return (
    <div className="space-y-7">
      <div className="space-y-2">
        <h1 className="text-2xl font-semibold tracking-tight">Forgot your password?</h1>
        <p className="text-sm text-muted-foreground">
          Enter your work email and we will send you a link to choose a new password. The link works for 30 minutes.
        </p>
      </div>
      {error && <Alert tone="error" title={error} />}
      <form onSubmit={onSubmit} className="space-y-5" noValidate>
        <Field label="Email" htmlFor="email" error={errors.email?.message}>
          <Input id="email" type="email" autoComplete="email" autoFocus placeholder="name@company.com" aria-invalid={!!errors.email} {...form.register("email")} />
        </Field>
        <Button type="submit" size="lg" className="w-full" loading={isSubmitting}>
          Send reset link
        </Button>
      </form>
      <Link href="/login" className="flex items-center justify-center gap-1.5 text-sm font-medium text-muted-foreground hover:text-foreground">
        <ArrowLeft className="size-4" />
        Back to sign in
      </Link>
    </div>
  );
}
