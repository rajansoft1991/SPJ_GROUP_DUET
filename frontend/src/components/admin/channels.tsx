"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useAdmin, useAdminCall, type ChannelSettings } from "@/lib/admin";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { AdminPage, fieldErrors, formError, Loaded } from "./shared";

export function EmailSetupView() {
  return (
    <ChannelPage title="Email setup" description="SMTP account for this company. Invoice email uses it when it is on; otherwise the server account is used.">
      {(s) => <EmailCard s={s} />}
    </ChannelPage>
  );
}

export function SmsSetupView() {
  return (
    <ChannelPage title="SMS setup" description="Saved for later billing and payment messages to customers. This screen does not send SMS yet.">
      {(s) => <SmsCard s={s} />}
    </ChannelPage>
  );
}

export function WhatsAppSetupView() {
  return (
    <ChannelPage title="WhatsApp" description="WhatsApp Business account for later customer messages. This screen does not send WhatsApp yet.">
      {(s) => <WhatsAppCard s={s} />}
    </ChannelPage>
  );
}

function ChannelPage({ title, description, children }: { title: string; description: string; children: (s: ChannelSettings) => React.ReactNode }) {
  const q = useAdmin<ChannelSettings>("channels");
  return (
    <AdminPage resource="admin.company" title={title} description={description}>
      <Loaded query={q}>{(s) => children(s)}</Loaded>
    </AdminPage>
  );
}

function EmailCard({ s }: { s: ChannelSettings }) {
  const cur = s.email;
  const { call, refresh } = useAdminCall();
  const [form, setForm] = useState({ enabled: cur.enabled, host: cur.host, port: String(cur.port || 587), user: cur.user, from: cur.from, password: "" });
  const set = (k: keyof typeof form, v: string | boolean) => setForm((f) => ({ ...f, [k]: v }));
  const save = useMutation({
    mutationFn: () =>
      call("channels/email", "PUT", {
        enabled: form.enabled,
        host: form.host,
        port: Number(form.port) || 0,
        user: form.user,
        from: form.from,
        password: form.password,
      }),
    onSuccess: () => {
      toast.success(form.enabled ? "Email setup is on." : "Email setup saved.");
      setForm((f) => ({ ...f, password: "" }));
      refresh();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["enabled", "host", "port", "user", "from", "password"]);
  const ro = !s.canEdit;
  return (
    <Card>
      <CardHeader title="SMTP" description="The password is stored sealed and is never shown again." action={cur.enabled ? <Badge tone="success">On</Badge> : <Badge>Off</Badge>} />
      <CardBody>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate();
          }}
        >
          {general && <Alert tone="error">{general}</Alert>}
          <Toggle id="email-on" label="Use this SMTP account" hint="When off, invoice email keeps using the server account if one is set." disabled={ro} checked={form.enabled} onChange={(v) => set("enabled", v)} />
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="SMTP host" htmlFor="email-host" error={errors.host}>
              <Input id="email-host" disabled={ro} maxLength={253} value={form.host} onChange={(e) => set("host", e.target.value)} />
            </Field>
            <Field label="Port" htmlFor="email-port" error={errors.port}>
              <Input id="email-port" disabled={ro} inputMode="numeric" value={form.port} onChange={(e) => set("port", e.target.value)} />
            </Field>
            <Field label="SMTP user" htmlFor="email-user" error={errors.user}>
              <Input id="email-user" disabled={ro} maxLength={200} value={form.user} onChange={(e) => set("user", e.target.value)} autoComplete="off" />
            </Field>
            <Field label="From address" htmlFor="email-from" error={errors.from}>
              <Input id="email-from" disabled={ro} type="email" value={form.from} onChange={(e) => set("from", e.target.value)} />
            </Field>
            <Field label="SMTP password" htmlFor="email-password" error={errors.password} hint={cur.passwordSet ? "A password is saved. Leave blank to keep it." : "Needed before email can be turned on."}>
              <Input id="email-password" disabled={ro} type="password" maxLength={200} value={form.password} onChange={(e) => set("password", e.target.value)} autoComplete="new-password" />
            </Field>
          </div>
          {!ro && (
            <Button type="submit" loading={save.isPending}>
              Save email setup
            </Button>
          )}
        </form>
      </CardBody>
    </Card>
  );
}

function SmsCard({ s }: { s: ChannelSettings }) {
  const cur = s.sms;
  const { call, refresh } = useAdminCall();
  const [form, setForm] = useState({ enabled: cur.enabled, provider: cur.provider, sender: cur.sender, apiUrl: cur.apiUrl, apiKey: "" });
  const set = (k: keyof typeof form, v: string | boolean) => setForm((f) => ({ ...f, [k]: v }));
  const save = useMutation({
    mutationFn: () => call("channels/sms", "PUT", { enabled: form.enabled, provider: form.provider, sender: form.sender, apiUrl: form.apiUrl, apiKey: form.apiKey }),
    onSuccess: () => {
      toast.success(form.enabled ? "SMS setup is on." : "SMS setup saved.");
      setForm((f) => ({ ...f, apiKey: "" }));
      refresh();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["enabled", "provider", "sender", "apiUrl", "apiKey"]);
  const ro = !s.canEdit;
  return (
    <Card>
      <CardHeader title="SMS provider" description="Used later to tell customers about bills and payments. The API key is stored sealed." action={cur.enabled ? <Badge tone="success">On</Badge> : <Badge>Off</Badge>} />
      <CardBody>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate();
          }}
        >
          {general && <Alert tone="error">{general}</Alert>}
          <Alert>Saving this account does not send any SMS. Billing and payment messages will use it later.</Alert>
          <Toggle id="sms-on" label="SMS account is ready" hint="Turn on only after the provider details are complete." disabled={ro} checked={form.enabled} onChange={(v) => set("enabled", v)} />
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Provider" htmlFor="sms-provider" error={errors.provider}>
              <Input id="sms-provider" disabled={ro} maxLength={80} value={form.provider} onChange={(e) => set("provider", e.target.value)} />
            </Field>
            <Field label="Sender ID" htmlFor="sms-sender" error={errors.sender}>
              <Input id="sms-sender" disabled={ro} maxLength={20} value={form.sender} onChange={(e) => set("sender", e.target.value)} />
            </Field>
            <Field label="API address" htmlFor="sms-url" error={errors.apiUrl}>
              <Input id="sms-url" disabled={ro} type="url" placeholder="https://" value={form.apiUrl} onChange={(e) => set("apiUrl", e.target.value)} />
            </Field>
            <Field label="API key" htmlFor="sms-key" error={errors.apiKey} hint={cur.apiKeySet ? "An API key is saved. Leave blank to keep it." : "Needed before SMS can be turned on."}>
              <Input id="sms-key" disabled={ro} type="password" maxLength={400} value={form.apiKey} onChange={(e) => set("apiKey", e.target.value)} autoComplete="new-password" />
            </Field>
          </div>
          {!ro && (
            <Button type="submit" loading={save.isPending}>
              Save SMS setup
            </Button>
          )}
        </form>
      </CardBody>
    </Card>
  );
}

function WhatsAppCard({ s }: { s: ChannelSettings }) {
  const cur = s.whatsapp;
  const { call, refresh } = useAdminCall();
  const [form, setForm] = useState({ enabled: cur.enabled, provider: cur.provider, phoneNumberId: cur.phoneNumberId, apiUrl: cur.apiUrl, token: "" });
  const set = (k: keyof typeof form, v: string | boolean) => setForm((f) => ({ ...f, [k]: v }));
  const save = useMutation({
    mutationFn: () =>
      call("channels/whatsapp", "PUT", {
        enabled: form.enabled,
        provider: form.provider,
        phoneNumberId: form.phoneNumberId,
        apiUrl: form.apiUrl,
        token: form.token,
      }),
    onSuccess: () => {
      toast.success(form.enabled ? "WhatsApp setup is on." : "WhatsApp setup saved.");
      setForm((f) => ({ ...f, token: "" }));
      refresh();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["enabled", "provider", "phoneNumberId", "apiUrl", "token"]);
  const ro = !s.canEdit;
  return (
    <Card>
      <CardHeader title="WhatsApp Business" description="The access token is stored sealed and is never shown again." action={cur.enabled ? <Badge tone="success">On</Badge> : <Badge>Off</Badge>} />
      <CardBody>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate();
          }}
        >
          {general && <Alert tone="error">{general}</Alert>}
          <Alert>Saving this account does not send any WhatsApp message.</Alert>
          <Toggle id="wa-on" label="WhatsApp account is ready" hint="Turn on only after the provider details are complete." disabled={ro} checked={form.enabled} onChange={(v) => set("enabled", v)} />
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Provider" htmlFor="wa-provider" error={errors.provider}>
              <Input id="wa-provider" disabled={ro} maxLength={80} value={form.provider} onChange={(e) => set("provider", e.target.value)} />
            </Field>
            <Field label="Phone number ID" htmlFor="wa-phone" error={errors.phoneNumberId}>
              <Input id="wa-phone" disabled={ro} maxLength={40} value={form.phoneNumberId} onChange={(e) => set("phoneNumberId", e.target.value)} />
            </Field>
            <Field label="API address" htmlFor="wa-url" error={errors.apiUrl}>
              <Input id="wa-url" disabled={ro} type="url" placeholder="https://" value={form.apiUrl} onChange={(e) => set("apiUrl", e.target.value)} />
            </Field>
            <Field label="Access token" htmlFor="wa-token" error={errors.token} hint={cur.tokenSet ? "A token is saved. Leave blank to keep it." : "Needed before WhatsApp can be turned on."}>
              <Input id="wa-token" disabled={ro} type="password" maxLength={800} value={form.token} onChange={(e) => set("token", e.target.value)} autoComplete="new-password" />
            </Field>
          </div>
          {!ro && (
            <Button type="submit" loading={save.isPending}>
              Save WhatsApp setup
            </Button>
          )}
        </form>
      </CardBody>
    </Card>
  );
}

function Toggle({
  id,
  label,
  hint,
  disabled,
  checked,
  onChange,
}: {
  id: string;
  label: string;
  hint: string;
  disabled: boolean;
  checked: boolean;
  onChange: (v: boolean) => void;
}) {
  return (
    <div className="flex items-start justify-between gap-4 rounded-lg border p-3">
      <div>
        <label htmlFor={id} className="text-sm font-medium">
          {label}
        </label>
        <p className="text-[0.8125rem] text-muted-foreground">{hint}</p>
      </div>
      <Switch id={id} disabled={disabled} checked={checked} onCheckedChange={onChange} />
    </div>
  );
}
