"use client";

import { Checkbox as C, Dialog as D, Switch as S } from "radix-ui";
import { Check, ChevronDown, Minus, X } from "lucide-react";
import { Children, isValidElement, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { matchesSearch } from "@/lib/search";
import { cn } from "@/lib/utils";
import { Button } from "./button";

const field =
  "w-full min-w-0 rounded-md border border-input bg-card text-sm shadow-xs transition-[color,box-shadow] disabled:cursor-not-allowed disabled:bg-muted disabled:text-muted-foreground disabled:opacity-50 focus-visible:border-primary focus-visible:outline-none focus-visible:ring-3 focus-visible:ring-primary/20 aria-invalid:border-destructive aria-invalid:ring-destructive/20";

type SelectOption = { value: string; label: string; disabled?: boolean; group?: string };

function optionText(node: ReactNode): string {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(optionText).join("");
  if (isValidElement<{ children?: ReactNode }>(node)) return optionText(node.props.children);
  return "";
}

function selectOptions(children: ReactNode, group?: string): SelectOption[] {
  const out: SelectOption[] = [];
  Children.forEach(children, (child) => {
    if (!isValidElement<{ children?: ReactNode; label?: string; value?: string | number; disabled?: boolean }>(child)) return;
    if (child.type === "optgroup") {
      out.push(...selectOptions(child.props.children, child.props.label));
      return;
    }
    if (child.type !== "option") return;
    const label = optionText(child.props.children).replace(/\s+/g, " ").trim();
    out.push({ value: String(child.props.value ?? label), label, disabled: child.props.disabled, group });
  });
  return out;
}

function optionFields(label: string) {
  const cut = label.indexOf(" · ");
  if (cut > 0) return { code: label, name: label.slice(cut + 3).trim() || label };
  return { code: label, name: label };
}

/** Dropdown search: digits match the code, letters match the name beside it. */
export function Select({ className, children, onChange, onMouseDown, onKeyDown, disabled, ...props }: React.ComponentProps<"select">) {
  const box = useRef<HTMLDivElement>(null);
  const menu = useRef<HTMLDivElement>(null);
  const select = useRef<HTMLSelectElement>(null);
  const listId = useId();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [place, setPlace] = useState<{ top: number; left: number; width: number; up: boolean } | null>(null);
  const [picked, setPicked] = useState(String(props.value ?? props.defaultValue ?? ""));
  const selected = props.value !== undefined ? String(props.value) : picked;
  const options = selectOptions(children);
  const shown = options.filter((option) => matchesSearch(query, optionFields(option.label)));

  useEffect(() => {
    if (!open) return;
    const close = (event: MouseEvent) => {
      const target = event.target as Node;
      if (!box.current?.contains(target) && !menu.current?.contains(target)) setOpen(false);
    };
    document.addEventListener("mousedown", close);
    return () => document.removeEventListener("mousedown", close);
  }, [open]);

  useLayoutEffect(() => {
    if (!open) return;
    const locate = () => {
      const r = box.current?.getBoundingClientRect();
      if (!r) return;
      const width = Math.max(r.width, 192);
      const left = Math.max(8, Math.min(r.left, window.innerWidth - width - 8));
      const below = window.innerHeight - r.bottom;
      const up = below < 220 && r.top > below;
      setPlace({ top: up ? r.top - 4 : r.bottom + 4, left, width, up });
    };
    locate();
    window.addEventListener("scroll", locate, true);
    window.addEventListener("resize", locate);
    return () => {
      window.removeEventListener("scroll", locate, true);
      window.removeEventListener("resize", locate);
    };
  }, [open, shown.length]);

  const choose = (value: string) => {
    const el = select.current;
    if (!el || el.disabled) return;
    el.value = value;
    el.dispatchEvent(new Event("change", { bubbles: true }));
    setOpen(false);
    setQuery("");
  };

  return (
    <div ref={box} className={cn("relative", className)}>
      <select
        ref={select}
        className={cn(field, "h-10 appearance-none pl-3 pr-9")}
        disabled={disabled}
        aria-expanded={open}
        aria-controls={open ? listId : undefined}
        {...props}
        onChange={(event) => {
          setPicked(event.target.value);
          onChange?.(event);
        }}
        onMouseDown={(event) => {
          onMouseDown?.(event);
          if (disabled || event.defaultPrevented) return;
          event.preventDefault();
          setOpen((cur) => !cur);
          setQuery("");
        }}
        onKeyDown={(event) => {
          onKeyDown?.(event);
          if (disabled || event.defaultPrevented) return;
          if (event.key === "Escape") setOpen(false);
          if (event.key === "ArrowDown" || event.key === "Enter" || event.key === " ") {
            event.preventDefault();
            setOpen(true);
          }
        }}
      >
        {children}
      </select>
      <ChevronDown className="pointer-events-none absolute right-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
      {open && !disabled && place && createPortal(
        <div
          ref={menu}
          className="fixed z-50 max-h-64 overflow-auto rounded-md border bg-popover p-1 shadow-lg"
          style={{ top: place.top, left: place.left, width: place.width, transform: place.up ? "translateY(-100%)" : undefined }}
        >
          <input
            autoFocus
            aria-label="Search"
            aria-controls={listId}
            className={cn(field, "mb-1 h-9 px-2")}
            value={query}
            placeholder="Search"
            onChange={(event) => setQuery(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Escape") setOpen(false);
              if (event.key === "Enter") {
                const first = shown.find((option) => !option.disabled);
                if (first) choose(first.value);
              }
            }}
          />
          <div id={listId} role="listbox">
            {shown.length === 0 && <p className="px-2 py-1.5 text-sm text-muted-foreground">No match</p>}
            {shown.map((option) => (
              <button
                key={`${option.group ?? ""}:${option.value}:${option.label}`}
                type="button"
                role="option"
                data-value={option.value}
                disabled={option.disabled}
                aria-selected={selected === option.value}
                className="flex w-full rounded px-2 py-1.5 text-left text-sm hover:bg-hover disabled:opacity-50"
                onMouseDown={(event) => event.preventDefault()}
                onClick={() => choose(option.value)}
              >
                {option.group ? `${option.group} · ${option.label}` : option.label}
              </button>
            ))}
          </div>
        </div>,
        document.body,
      )}
    </div>
  );
}

export function Textarea({ className, ...props }: React.ComponentProps<"textarea">) {
  return <textarea className={cn(field, "min-h-20 px-3 py-2 placeholder:text-muted-foreground/70", className)} {...props} />;
}

export function Checkbox({
  className,
  checked,
  ...props
}: React.ComponentProps<typeof C.Root>) {
  return (
    <C.Root
      checked={checked}
      className={cn(
        "peer flex size-4 shrink-0 items-center justify-center rounded-[4px] border border-input bg-card shadow-xs transition-colors",
        "focus-visible:outline-none focus-visible:ring-3 focus-visible:ring-primary/25 disabled:cursor-not-allowed disabled:opacity-40",
        "data-[state=checked]:border-primary data-[state=checked]:bg-primary data-[state=checked]:text-primary-foreground",
        "data-[state=indeterminate]:border-primary data-[state=indeterminate]:bg-primary data-[state=indeterminate]:text-primary-foreground",
        className,
      )}
      {...props}
    >
      <C.Indicator>
        {checked === "indeterminate" ? <Minus className="size-3" strokeWidth={3} /> : <Check className="size-3" strokeWidth={3} />}
      </C.Indicator>
    </C.Root>
  );
}

export function Switch({ className, size = "md", ...props }: React.ComponentProps<typeof S.Root> & { size?: "sm" | "md" }) {
  const small = size === "sm";
  return (
    <S.Root
      className={cn(
        "inline-flex shrink-0 cursor-pointer items-center rounded-full border border-transparent bg-input transition-colors",
        small ? "h-3.5 w-6" : "h-5 w-9",
        "focus-visible:outline-none focus-visible:ring-3 focus-visible:ring-primary/25 disabled:cursor-not-allowed disabled:opacity-50",
        "data-[state=checked]:bg-primary",
        className,
      )}
      {...props}
    >
      <S.Thumb className={cn("block rounded-full bg-white shadow-sm transition-transform", small ? "size-2.5 translate-x-0.5 data-[state=checked]:translate-x-[0.7rem]" : "size-4 translate-x-0.5 data-[state=checked]:translate-x-[1.125rem]")} />
    </S.Root>
  );
}

// ---------- Tables ----------

export function Table({ className, ...props }: React.ComponentProps<"table">) {
  return (
    <div className="overflow-x-auto">
      <table className={cn("w-full text-sm", className)} {...props} />
    </div>
  );
}

export function THead({ className, ...props }: React.ComponentProps<"thead">) {
  return <thead className={cn("bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground", className)} {...props} />;
}

export function TH({ className, ...props }: React.ComponentProps<"th">) {
  return <th className={cn("whitespace-nowrap px-4 py-2.5 font-medium", className)} {...props} />;
}

export function TR({ className, ...props }: React.ComponentProps<"tr">) {
  return <tr className={cn("border-t transition-colors", className)} {...props} />;
}

export function TD({ className, ...props }: React.ComponentProps<"td">) {
  return <td className={cn("px-4 py-3 align-middle", className)} {...props} />;
}

export function EmptyState({ icon, title, children }: { icon: React.ReactNode; title: string; children?: React.ReactNode }) {
  return (
    <div className="flex flex-col items-center gap-2 px-6 py-14 text-center">
      <span className="mb-1 flex size-11 items-center justify-center rounded-xl bg-muted text-muted-foreground [&_svg]:size-5">{icon}</span>
      <p className="font-medium">{title}</p>
      {children && <div className="max-w-md text-[0.8125rem] text-muted-foreground">{children}</div>}
    </div>
  );
}

// ---------- Form dialog ----------

/** A dialog with a visible header, a scrolling body and a footer for its buttons. */
export function FormDialog({
  open,
  onOpenChange,
  title,
  description,
  children,
  footer,
  className,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description?: React.ReactNode;
  children: React.ReactNode;
  footer: React.ReactNode;
  className?: string;
}) {
  return (
    <D.Root open={open} onOpenChange={onOpenChange}>
      <D.Portal>
        <D.Overlay className="fixed inset-0 z-50 bg-black/40 backdrop-blur-[2px] data-[state=open]:animate-in" />
        <D.Content
          className={cn(
            "fixed left-1/2 top-1/2 z-50 flex max-h-[min(44rem,calc(100vh-2rem))] w-[calc(100%-2rem)] max-w-lg -translate-x-1/2 -translate-y-1/2 flex-col overflow-hidden rounded-xl border bg-popover shadow-2xl outline-none data-[state=open]:animate-in",
            className,
          )}
        >
          <div className="flex items-start justify-between gap-4 border-b px-5 py-4">
            <div className="space-y-1">
              <D.Title className="text-base font-semibold">{title}</D.Title>
              {description ? (
                <D.Description className="text-[0.8125rem] text-muted-foreground">{description}</D.Description>
              ) : (
                <D.Description className="sr-only">{title}</D.Description>
              )}
            </div>
            <D.Close className="rounded-md p-1 text-muted-foreground hover:bg-hover hover:text-foreground" aria-label="Close">
              <X className="size-4" />
            </D.Close>
          </div>
          <div className="scrollbar-thin flex-1 overflow-y-auto px-5 py-5">{children}</div>
          <div className="flex items-center justify-end gap-2 border-t bg-muted/30 px-5 py-3">{footer}</div>
        </D.Content>
      </D.Portal>
    </D.Root>
  );
}

/** Asks before an action that is hard to undo. */
export function ConfirmDialog({
  open,
  onOpenChange,
  title,
  children,
  confirmLabel,
  destructive,
  loading,
  onConfirm,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  children: React.ReactNode;
  confirmLabel: string;
  destructive?: boolean;
  loading?: boolean;
  onConfirm: () => void;
}) {
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={title}
      className="max-w-md"
      footer={
        <>
          <Button variant="ghost" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button variant={destructive ? "destructive" : "primary"} loading={loading} onClick={onConfirm}>
            {confirmLabel}
          </Button>
        </>
      }
    >
      <div className="space-y-2 text-sm text-muted-foreground">{children}</div>
    </FormDialog>
  );
}
