// React counterparts of the Astro components (same classes from global.css,
// same pictograms from lib/icons.ts), for the islands.
import { useId, type ComponentProps, type ReactNode } from "react";
import { icons, type IconName } from "../../lib/icons";
import { tones, type Tone } from "../../lib/tones";

export function Icon({ name, size = 24, className, label }: { name: IconName; size?: number; className?: string; label?: string }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.8}
      className={`shrink-0 ${className ?? ""}`}
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      focusable="false"
    >
      <path d={icons[name]} />
    </svg>
  );
}

type ButtonProps = ComponentProps<"button"> & { arrow?: boolean };
export function Button({ arrow = true, children, className, type = "button", ...rest }: ButtonProps) {
  return (
    <button type={type} className={`btn ${className ?? ""}`} {...rest}>
      {children}
      {arrow && <Icon name="arrow" />}
    </button>
  );
}

export function ButtonLink({ href, children, className }: { href: string; children: ReactNode; className?: string }) {
  return (
    <a className={`btn ${className ?? ""}`} href={href}>
      {children}
      <Icon name="arrow" />
    </a>
  );
}

/** An action that looks like a link (secondary action of the charter). */
export function LinkButton({ className, type = "button", ...rest }: ComponentProps<"button">) {
  return <button type={type} className={`link cursor-pointer text-left disabled:cursor-not-allowed disabled:text-disabled-text ${className ?? ""}`} {...rest} />;
}

export function Status({ tone, icon, children }: { tone: Tone; icon?: IconName; children: ReactNode }) {
  const t = tones[tone];
  return (
    <span className={`inline-flex items-center gap-2 rounded-md px-3 py-2 text-label ${t.bg} ${t.text}`}>
      <Icon name={icon ?? t.icon} />
      {children}
    </span>
  );
}

export function Message({ tone, title, children, icon, role }: { tone: Tone; title: string; children?: ReactNode; icon?: IconName; role?: "status" | "alert" }) {
  const t = tones[tone];
  return (
    <div className={`flex gap-3 rounded-xl px-5 py-4.5 ${t.bg}`} role={role}>
      <Icon name={icon ?? t.icon} className={t.text} />
      <div className="flex min-w-0 flex-col gap-1.5">
        <p className={`text-label ${t.text}`}>{title}</p>
        {children && <div className="text-body text-ink">{children}</div>}
      </div>
    </div>
  );
}

export function Intro({ eyebrow, title, lead, children }: { eyebrow: string; title: string; lead?: ReactNode; children?: ReactNode }) {
  return (
    <div className="flex max-w-[52rem] flex-col gap-3 py-6.5 md:py-9">
      <p className="eyebrow">{eyebrow}</p>
      <h1 className="title-page" tabIndex={-1}>
        {title}
      </h1>
      {lead && <p className="lead">{lead}</p>}
      {children}
    </div>
  );
}

type FieldProps = {
  label: string;
  help?: string | undefined;
  error?: string | null;
  multiline?: boolean;
} & Omit<ComponentProps<"input">, "id"> &
  Pick<ComponentProps<"textarea">, "rows">;

/** Labelled input with help text and an error announced to screen readers. */
export function Field({ label, help, error, multiline, rows = 8, className, ...input }: FieldProps) {
  const id = useId();
  const describedBy = [help && `${id}-help`, error && `${id}-error`].filter(Boolean).join(" ") || undefined;
  const common = { id, "aria-invalid": error ? true : undefined, "aria-describedby": describedBy };
  return (
    <div className={`flex flex-col gap-2 ${className ?? ""}`}>
      <label htmlFor={id} className="text-label text-ink">
        {label}
      </label>
      {multiline ? (
        <textarea {...common} rows={rows} className="field py-3.5" {...(input as ComponentProps<"textarea">)} />
      ) : (
        <input {...common} className="field" {...input} />
      )}
      {error ? (
        <p id={`${id}-error`} className="flex items-start gap-2 text-small text-error">
          <Icon name="warning" size={20} />
          {error}
        </p>
      ) : (
        help && (
          <p id={`${id}-help`} className="text-small text-muted">
            {help}
          </p>
        )
      )}
    </div>
  );
}

export function Chip({ tone, children }: { tone: "neutral" | "found" | "missing"; children: ReactNode }) {
  const cls =
    tone === "found"
      ? "bg-success-bg text-success"
      : tone === "missing"
        ? "border border-dashed border-warning bg-warning-bg text-warning"
        : "border border-line bg-white text-ink";
  return (
    <li className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-small ${cls}`}>
      {tone === "found" && <Icon name="check" size={16} />}
      {children}
    </li>
  );
}

/** Polite live region: progress and confirmations are read out. */
export function Live({ children }: { children: ReactNode }) {
  return (
    <p role="status" className="text-body text-muted">
      {children}
    </p>
  );
}
