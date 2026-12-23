import React from "react";
import { Loader2, Search } from "lucide-react";
import { cx } from "../lib/format";

export function Button({
  variant = "secondary",
  size = "sm",
  loading = false,
  className,
  disabled,
  children,
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: "primary" | "secondary" | "ghost" | "danger";
  size?: "xs" | "sm" | "md";
  loading?: boolean;
}) {
  return (
    <button
      type="button"
      disabled={disabled || loading}
      className={cx(
        "inline-flex items-center justify-center gap-1.5 rounded-md font-medium whitespace-nowrap transition-colors select-none cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed",
        size === "xs" && "h-7 px-2.5 text-[12.5px]",
        size === "sm" && "h-8 px-3 text-xs",
        size === "md" && "h-9 px-4 text-sm",
        variant === "primary" && "bg-accent text-accent-ink hover:bg-accent-hover font-semibold",
        variant === "secondary" && "bg-surface text-ink border border-line-strong hover:bg-surface-2",
        variant === "ghost" && "bg-transparent text-ink-2 hover:text-ink hover:bg-surface-2",
        variant === "danger" && "bg-danger/15 text-danger border border-danger/35 hover:bg-danger/25",
        className,
      )}
      {...props}
    >
      {loading && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
      {children}
    </button>
  );
}

export function SectionLink({ href, current, onSelect, children }: {
  href: string;
  current: boolean;
  onSelect: () => void;
  children: React.ReactNode;
}) {
  return (
    <a
      href={href}
      aria-current={current ? "page" : undefined}
      onClick={(event) => {
        if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        onSelect();
      }}
      className={cx(
        "inline-flex min-h-10 items-center justify-center gap-2 rounded-lg border px-3 py-1.5 text-xs font-semibold transition-colors [&>svg]:shrink-0 max-[380px]:gap-1 max-[380px]:px-1.5",
        current
          ? "border-accent bg-accent-soft text-ink [&>svg]:text-accent"
          : "border-line-strong bg-surface text-ink-2 hover:border-accent/60 hover:bg-surface-hover hover:text-ink",
      )}
    >
      {children}
    </a>
  );
}

export function FilterInput({ label, value, onChange }: {
  label: string;
  value: string;
  onChange: (value: string) => void;
}) {
  return (
    <label className="relative flex min-w-44 flex-1 items-center sm:max-w-xs">
      <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-ink-3" />
      <input
        type="search"
        aria-label={label}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={`${label}…`}
        className="h-8 w-full rounded-md border border-line-strong bg-surface pl-8 pr-2.5 text-xs text-ink placeholder:text-ink-3"
      />
    </label>
  );
}

export function Pill({
  active = false,
  count,
  tone = "default",
  children,
  onClick,
}: {
  active?: boolean;
  count?: number;
  tone?: "default" | "warn" | "ok" | "muted";
  children: React.ReactNode;
  onClick?: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={active}
      className={cx(
        "inline-flex items-center gap-1.5 h-8 px-2.5 rounded-md text-[12.5px] font-medium border transition-colors cursor-pointer whitespace-nowrap",
        active
          ? "bg-accent-soft text-ink border-accent/70"
          : tone === "muted"
            ? "bg-transparent text-ink-2 border-line hover:bg-surface-2 hover:text-ink hover:border-line-strong"
            : "bg-surface text-ink-2 border-line-strong hover:bg-surface-hover hover:text-ink hover:border-accent/50",
      )}
    >
      <span className="inline-flex items-center gap-1.5">{children}</span>
      {count !== undefined && (
        <span
          className={cx(
            "tabular-nums text-[11.5px]",
            active ? "text-accent" : tone === "warn" ? "text-warn" : tone === "ok" ? "text-ok" : "text-ink-3",
          )}
        >
          {count.toLocaleString()}
        </span>
      )}
    </button>
  );
}

export function AssetChip({
  label,
  present,
  title,
  warn,
}: {
  label: string;
  present: boolean;
  title?: string;
  warn?: boolean;
}) {
  return (
    <span
      title={title}
      className={cx(
        "inline-flex items-center justify-center h-4 min-w-[20px] px-1 rounded text-[11px] font-semibold tracking-wide border tabular-nums",
        warn
          ? "border-warn/40 bg-warn/12 text-warn"
          : present
            ? "border-ok/30 bg-ok/12 text-ok"
            : "border-line bg-transparent text-ink-3/60",
      )}
    >
      {label}
    </span>
  );
}

export function ProgressBar({
  label,
  done,
  total,
  indeterminate = false,
}: {
  label: string;
  done?: number;
  total?: number;
  indeterminate?: boolean;
}) {
  const pct = !indeterminate && total && total > 0 ? Math.min(100, Math.floor(((done || 0) / total) * 100)) : null;
  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex items-center justify-between text-[12.5px] text-ink-2">
        <span className="truncate">{label}</span>
        {pct !== null && (
          <span className="tabular-nums text-ink-3 ml-2 shrink-0">
            {pct}% ({(done || 0).toLocaleString()}/{(total || 0).toLocaleString()})
          </span>
        )}
      </div>
      {pct === null ? (
        <Loader2 role="status" aria-label={label} className="h-4 w-4 animate-spin text-accent" />
      ) : (
        <div role="progressbar" aria-label={label} aria-valuenow={pct} className="h-1.5 w-full overflow-hidden rounded-full bg-surface-2">
          <div className="h-full rounded-full bg-accent transition-[width] duration-200" style={{ width: `${pct}%` }} />
        </div>
      )}
    </div>
  );
}

export function EmptyBox({
  icon,
  title,
  subtitle,
  action,
}: {
  icon?: React.ReactNode;
  title: string;
  subtitle?: string;
  action?: React.ReactNode;
}) {
  return (
    <div className="flex flex-col items-center justify-center gap-2 py-16 px-6 text-center text-ink-3">
      {icon && <div className="text-ink-3/70">{icon}</div>}
      <div className="text-sm font-semibold text-ink-2">{title}</div>
      {subtitle && <div className="max-w-sm text-xs text-ink-3">{subtitle}</div>}
      {action && <div className="mt-2">{action}</div>}
    </div>
  );
}
