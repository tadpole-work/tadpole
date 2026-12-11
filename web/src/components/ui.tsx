import type { ButtonHTMLAttributes, CSSProperties, ReactNode } from "react";

export type ButtonTone = "primary" | "solid" | "secondary" | "ghost" | "danger";
export type ButtonSize = "sm" | "md" | "lg";

type ButtonLook = { tone?: ButtonTone; size?: ButtonSize; children: ReactNode };

export function ButtonLink({ tone = "solid", size = "md", href, children }: ButtonLook & { href: string }) {
  return (
    <a className="button" data-tone={tone} data-size={size} href={href}>
      {children}
    </a>
  );
}

export function Button({
  tone = "solid",
  size = "md",
  children,
  ...rest
}: ButtonLook & Omit<ButtonHTMLAttributes<HTMLButtonElement>, "children">) {
  return (
    <button type="button" className="button" data-tone={tone} data-size={size} {...rest}>
      {children}
    </button>
  );
}

export function Icon({ name, className }: { name: string; className?: string }) {
  const style = { "--icon": `url(/icons/${name}.svg)` } as CSSProperties;
  return <span aria-hidden="true" className={className ? `icon ${className}` : "icon"} style={style} />;
}

export function Chip({ children }: { children: ReactNode }) {
  return <span className="chip">{children}</span>;
}

export type Status = "waiting" | "approved";

export function StatusChip({ status, children }: { status: Status; children: ReactNode }) {
  return (
    <span className="status" data-status={status}>
      {children}
    </span>
  );
}

export function DotSeparator() {
  return (
    <span className="dot-separator" aria-hidden="true">
      ·
    </span>
  );
}

export function NumberedStep({ number, title, text }: { number: string; title: string; text: ReactNode }) {
  return (
    <li className="numbered-step">
      <span className="number">{number}</span>
      <div>
        <p className="title">{title}</p>
        <p className="text">{text}</p>
      </div>
    </li>
  );
}
