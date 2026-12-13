"use client";

import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { QRCodeSVG } from "qrcode.react";
import { Check, Copy, Download, ShieldCheck, ShieldOff, Smartphone } from "lucide-react";
import { toast } from "sonner";
import { api, ApiError, errorMessage } from "@/lib/api";
import { formatDateTime } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Alert, Badge, Card, CardBody, CardHeader, Skeleton } from "@/components/ui/display";
import { Field, Input, PasswordInput } from "@/components/ui/form";
import { FormDialog } from "@/components/ui/controls";

export type MFAStatus = { enabled: boolean; enabledAt: string | null; required: boolean; recoveryCodesLeft: number };
type Setup = { secret: string; otpauthUrl: string; account: string };

/** Splits an API error into field messages and a general message. */
function readError(err: unknown) {
  if (err instanceof ApiError && err.fields) return { fields: err.fields, message: null as string | null };
  return { fields: {} as Record<string, string>, message: errorMessage(err) };
}

/** A six-digit code box that suits phone keyboards and password managers. */
function CodeInput(props: React.ComponentProps<"input">) {
  return (
    <Input
      inputMode="numeric"
      autoComplete="one-time-code"
      maxLength={7}
      placeholder="123 456"
      className="font-mono tracking-[0.3em]"
      {...props}
    />
  );
}

/** The recovery codes, shown once, with copy and download. */
export function RecoveryCodes({ codes, email }: { codes: string[]; email: string }) {
  const [copied, setCopied] = useState(false);
  const text = codes.join("\n");
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      toast.error("Could not copy. Select the codes and copy them by hand.");
    }
  };
  const download = () => {
    const body = `SPJ_GROUP_DUET recovery codes for ${email}\nEach code works once. Keep them somewhere safe.\n\n${text}\n`;
    const url = URL.createObjectURL(new Blob([body], { type: "text/plain" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = "spj-recovery-codes.txt";
    a.click();
    URL.revokeObjectURL(url);
  };
  return (
    <div className="space-y-3">
      <Alert tone="info" title="Save these recovery codes now">
        If you lose your phone, each code lets you sign in once. They are shown only this time.
      </Alert>
      <ul className="grid grid-cols-2 gap-2 rounded-lg border bg-muted/30 p-4 font-mono text-sm">
        {codes.map((c) => (
          <li key={c}>{c}</li>
        ))}
      </ul>
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" size="sm" onClick={copy}>
          {copied ? <Check /> : <Copy />}
          {copied ? "Copied" : "Copy"}
        </Button>
        <Button type="button" variant="outline" size="sm" onClick={download}>
          <Download />
          Download
        </Button>
      </div>
    </div>
  );
}

/**
 * The whole setup: confirm the password, scan the QR code, type a code from the app, then save
 * the recovery codes. `onDone` runs after the user has seen the codes.
 */
export function TwoStepSetup({ email, onDone, doneLabel = "I have saved them" }: { email: string; onDone: () => void; doneLabel?: string }) {
  const [step, setStep] = useState<"password" | "scan" | "codes">("password");
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [setup, setSetup] = useState<Setup | null>(null);
  const [codes, setCodes] = useState<string[]>([]);
  const [fields, setFields] = useState<Record<string, string>>({});
  const [message, setMessage] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const start = async (e: React.FormEvent) => {
    e.preventDefault();
    setFields({});
    setMessage(null);
    if (!password) {
      setFields({ password: "Enter your password." });
      return;
    }
    setBusy(true);
    try {
      setSetup(await api<Setup>("/me/mfa/setup", { method: "POST", body: { password } }));
      setPassword("");
      setStep("scan");
    } catch (err) {
      const r = readError(err);
      setFields(r.fields);
      setMessage(r.message);
    } finally {
      setBusy(false);
    }
  };

  const enable = async (e: React.FormEvent) => {
    e.preventDefault();
    setFields({});
    setMessage(null);
    if (code.replace(/\s/g, "").length !== 6) {
      setFields({ code: "Enter the 6-digit code from your app." });
      return;
    }
    setBusy(true);
    try {
      const res = await api<{ recoveryCodes: string[] }>("/me/mfa/enable", { method: "POST", body: { code } });
      setCodes(res.recoveryCodes);
      setStep("codes");
    } catch (err) {
      const r = readError(err);
      setFields(r.fields);
      setMessage(r.message);
      if (err instanceof ApiError && err.code === "mfa_not_started") setStep("password");
    } finally {
      setBusy(false);
    }
  };

  if (step === "password") {
    return (
      <form onSubmit={start} className="space-y-4" noValidate>
        {message && <Alert tone="error" title={message} />}
        <p className="text-sm text-muted-foreground">
          You need an authenticator app on your phone, such as Google Authenticator, Microsoft Authenticator or Authy.
        </p>
        <Field label="Your password" htmlFor="mfa-password" error={fields.password}>
          <PasswordInput
            id="mfa-password"
            autoComplete="current-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            aria-invalid={!!fields.password}
            autoFocus
          />
        </Field>
        <Button type="submit" loading={busy}>
          Continue
        </Button>
      </form>
    );
  }

  if (step === "scan" && setup) {
    return (
      <form onSubmit={enable} className="space-y-5" noValidate>
        {message && <Alert tone="error" title={message} />}
        <ol className="list-decimal space-y-1 pl-5 text-sm text-muted-foreground">
          <li>Open your authenticator app and add an account.</li>
          <li>Scan this QR code, or type the key below.</li>
          <li>Enter the 6-digit code the app shows.</li>
        </ol>
        <div className="flex flex-col items-center gap-4 sm:flex-row sm:items-start">
          <div className="rounded-lg border bg-white p-3">
            <QRCodeSVG value={setup.otpauthUrl} size={160} level="M" marginSize={0} aria-label="QR code for your authenticator app" />
          </div>
          <div className="min-w-0 space-y-1 text-sm">
            <p className="text-muted-foreground">Key for typing by hand</p>
            <p className="break-all font-mono font-medium">{setup.secret}</p>
            <p className="text-xs text-muted-foreground">Account: {setup.account} · time based</p>
          </div>
        </div>
        <Field label="Code from the app" htmlFor="mfa-code" error={fields.code}>
          <CodeInput id="mfa-code" value={code} onChange={(e) => setCode(e.target.value)} aria-invalid={!!fields.code} autoFocus />
        </Field>
        <Button type="submit" loading={busy}>
          Turn on two-step sign-in
        </Button>
      </form>
    );
  }

  return (
    <div className="space-y-4">
      <Alert tone="success" title="Two-step sign-in is on">
        Your other devices were signed out. Next time you sign in, you will also enter a code from your app.
      </Alert>
      <RecoveryCodes codes={codes} email={email} />
      <Button type="button" onClick={onDone}>
        {doneLabel}
      </Button>
    </div>
  );
}

/** Password and a current code, for turning it off or for new recovery codes. */
function ConfirmForm({
  id,
  onSubmit,
  fields,
  message,
}: {
  id: string;
  onSubmit: (password: string, code: string) => void;
  fields: Record<string, string>;
  message: string | null;
}) {
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  return (
    <form
      id={id}
      className="space-y-4"
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        onSubmit(password, code);
      }}
    >
      {message && <Alert tone="error" title={message} />}
      <Field label="Your password" htmlFor={`${id}-password`} error={fields.password}>
        <PasswordInput
          id={`${id}-password`}
          autoComplete="current-password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          aria-invalid={!!fields.password}
          autoFocus
        />
      </Field>
      <Field label="Code from your app, or a recovery code" htmlFor={`${id}-code`} error={fields.code}>
        <Input
          id={`${id}-code`}
          autoComplete="one-time-code"
          value={code}
          onChange={(e) => setCode(e.target.value)}
          aria-invalid={!!fields.code}
          className="font-mono"
        />
      </Field>
    </form>
  );
}

/** My account card: status, setup, new recovery codes and turning it off. */
export function TwoStepCard({ email }: { email: string }) {
  const qc = useQueryClient();
  const status = useQuery({ queryKey: ["mfa"], queryFn: () => api<MFAStatus>("/me/mfa") });
  const [dialog, setDialog] = useState<null | "setup" | "codes" | "off">(null);
  const [newCodes, setNewCodes] = useState<string[] | null>(null);
  const [fields, setFields] = useState<Record<string, string>>({});
  const [message, setMessage] = useState<string | null>(null);

  const refresh = () => {
    qc.invalidateQueries({ queryKey: ["mfa"] });
    qc.invalidateQueries({ queryKey: ["me"] });
    qc.invalidateQueries({ queryKey: ["sessions"] });
  };
  const open = (d: typeof dialog) => {
    setFields({});
    setMessage(null);
    setNewCodes(null);
    setDialog(d);
  };
  const onFail = (err: unknown) => {
    const r = readError(err);
    setFields(r.fields);
    setMessage(r.message);
  };

  const replace = useMutation({
    mutationFn: (v: { password: string; code: string }) => api<{ recoveryCodes: string[] }>("/me/mfa/recovery-codes", { method: "POST", body: v }),
    onSuccess: (r) => {
      setNewCodes(r.recoveryCodes);
      refresh();
    },
    onError: onFail,
  });
  const turnOff = useMutation({
    mutationFn: (v: { password: string; code: string }) => api("/me/mfa/disable", { method: "POST", body: v }),
    onSuccess: () => {
      toast.success("Two-step sign-in is off.");
      setDialog(null);
      refresh();
    },
    onError: onFail,
  });

  const s = status.data;
  return (
    <Card>
      <CardHeader
        title="Two-step sign-in"
        description="After your password, enter a code from an authenticator app on your phone. Someone who learns your password still cannot sign in."
      />
      <CardBody className="space-y-4">
        {!s ? (
          status.error ? (
            <Alert tone="error" title={errorMessage(status.error)} />
          ) : (
            <Skeleton className="h-16" />
          )
        ) : s.enabled ? (
          <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-start gap-3">
              <span className="flex size-10 shrink-0 items-center justify-center rounded-full bg-success/10 text-success">
                <ShieldCheck className="size-5" />
              </span>
              <div className="space-y-1 text-sm">
                <div className="flex items-center gap-2">
                  <span className="font-medium">On</span>
                  {s.required && <Badge tone="outline">Required by your administrator</Badge>}
                </div>
                <p className="text-muted-foreground">
                  Since {formatDateTime(s.enabledAt)} · {s.recoveryCodesLeft} recovery code{s.recoveryCodesLeft === 1 ? "" : "s"} left
                </p>
                {s.recoveryCodesLeft <= 3 && <p className="text-warning">Few recovery codes are left. Make new ones.</p>}
              </div>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button variant="outline" size="sm" onClick={() => open("codes")}>
                New recovery codes
              </Button>
              {!s.required && (
                <Button variant="ghost" size="sm" onClick={() => open("off")}>
                  <ShieldOff />
                  Turn off
                </Button>
              )}
            </div>
          </div>
        ) : (
          <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-start gap-3">
              <span className="flex size-10 shrink-0 items-center justify-center rounded-full bg-muted text-muted-foreground">
                <Smartphone className="size-5" />
              </span>
              <div className="space-y-1 text-sm">
                <p className="font-medium">Off</p>
                <p className="text-muted-foreground">Only your password protects this account.</p>
              </div>
            </div>
            <Button onClick={() => open("setup")}>
              <ShieldCheck />
              Set up
            </Button>
          </div>
        )}
      </CardBody>

      <FormDialog
        open={dialog === "setup"}
        onOpenChange={(o) => {
          if (!o) {
            setDialog(null);
            refresh();
          }
        }}
        title="Set up two-step sign-in"
        footer={
          <Button variant="ghost" onClick={() => setDialog(null)}>
            Close
          </Button>
        }
      >
        {dialog === "setup" && (
          <TwoStepSetup
            email={email}
            onDone={() => {
              setDialog(null);
              refresh();
            }}
          />
        )}
      </FormDialog>

      <FormDialog
        open={dialog === "codes"}
        onOpenChange={(o) => !o && setDialog(null)}
        title="New recovery codes"
        description="The old codes stop working as soon as the new ones are made."
        footer={
          newCodes ? (
            <Button onClick={() => setDialog(null)}>I have saved them</Button>
          ) : (
            <>
              <Button variant="ghost" onClick={() => setDialog(null)}>
                Cancel
              </Button>
              <Button type="submit" form="mfa-codes" loading={replace.isPending}>
                Make new codes
              </Button>
            </>
          )
        }
      >
        {dialog === "codes" &&
          (newCodes ? (
            <RecoveryCodes codes={newCodes} email={email} />
          ) : (
            <ConfirmForm id="mfa-codes" fields={fields} message={message} onSubmit={(password, code) => replace.mutate({ password, code })} />
          ))}
      </FormDialog>

      <FormDialog
        open={dialog === "off"}
        onOpenChange={(o) => !o && setDialog(null)}
        title="Turn off two-step sign-in?"
        description="After this, your password alone signs you in. Your recovery codes are deleted."
        footer={
          <>
            <Button variant="ghost" onClick={() => setDialog(null)}>
              Cancel
            </Button>
            <Button type="submit" form="mfa-off" variant="destructive" loading={turnOff.isPending}>
              Turn off
            </Button>
          </>
        }
      >
        {dialog === "off" && (
          <ConfirmForm id="mfa-off" fields={fields} message={message} onSubmit={(password, code) => turnOff.mutate({ password, code })} />
        )}
      </FormDialog>
    </Card>
  );
}
