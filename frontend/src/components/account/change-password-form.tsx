"use client";

import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useState } from "react";
import { api, ApiError, errorMessage } from "@/lib/api";
import { passwordOk } from "@/lib/password-policy";
import { Button } from "@/components/ui/button";
import { Alert } from "@/components/ui/display";
import { Field, PasswordChecklist, PasswordInput } from "@/components/ui/form";

const schema = z
  .object({
    currentPassword: z.string().min(1, "Enter your current password."),
    newPassword: z.string().min(1, "Choose a new password."),
    confirm: z.string().min(1, "Type the new password again."),
  })
  .refine((v) => v.newPassword === v.confirm, { path: ["confirm"], message: "The passwords do not match." });
type Values = z.infer<typeof schema>;

export function ChangePasswordForm({
  email,
  onDone,
  submitLabel = "Change password",
}: {
  email: string;
  onDone: (message: string) => void;
  submitLabel?: string;
}) {
  const [error, setError] = useState<string | null>(null);
  const form = useForm<Values>({
    resolver: zodResolver(schema),
    defaultValues: { currentPassword: "", newPassword: "", confirm: "" },
  });
  const pw = useWatch({ control: form.control, name: "newPassword" });
  const { errors, isSubmitting } = form.formState;

  const onSubmit = form.handleSubmit(async (v) => {
    setError(null);
    if (!passwordOk(v.newPassword, email)) {
      form.setError("newPassword", { message: "The new password does not meet every rule below." });
      return;
    }
    try {
      const res = await api<{ message: string }>("/auth/change-password", {
        method: "POST",
        body: { currentPassword: v.currentPassword, newPassword: v.newPassword },
      });
      form.reset();
      onDone(res.message);
    } catch (err) {
      if (err instanceof ApiError && err.fields) {
        for (const [k, msg] of Object.entries(err.fields)) {
          if (k === "currentPassword" || k === "newPassword") form.setError(k, { message: msg });
        }
      } else {
        setError(errorMessage(err));
      }
    }
  });

  return (
    <form onSubmit={onSubmit} className="space-y-5" noValidate>
      {error && <Alert tone="error" title={error} />}
      <Field label="Current password" htmlFor="currentPassword" error={errors.currentPassword?.message}>
        <PasswordInput id="currentPassword" autoComplete="current-password" aria-invalid={!!errors.currentPassword} {...form.register("currentPassword")} />
      </Field>
      <Field label="New password" htmlFor="newPassword" error={errors.newPassword?.message}>
        <PasswordInput id="newPassword" autoComplete="new-password" aria-invalid={!!errors.newPassword} {...form.register("newPassword")} />
      </Field>
      <PasswordChecklist password={pw} email={email} />
      <Field label="Confirm new password" htmlFor="confirm" error={errors.confirm?.message}>
        <PasswordInput id="confirm" autoComplete="new-password" aria-invalid={!!errors.confirm} {...form.register("confirm")} />
      </Field>
      <p className="text-[0.8125rem] text-muted-foreground">
        You cannot reuse any of your last 5 passwords. Your other devices will be signed out.
      </p>
      <Button type="submit" loading={isSubmitting}>
        {submitLabel}
      </Button>
    </form>
  );
}
