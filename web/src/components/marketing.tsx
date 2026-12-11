import type { ReactNode } from "react";
import { Icon } from "./ui";

export function StepCard({ title, text, children }: { title: string; text: string; children: ReactNode }) {
  return (
    <div className="step-card">
      <div className="snippet">{children}</div>
      <div className="text">
        <h3>{title}</h3>
        <p>{text}</p>
      </div>
    </div>
  );
}

export function DitherGlow({
  tone = "accent",
  anchor = "top",
}: {
  tone?: "accent" | "ink";
  anchor?: "top" | "bottom" | "edges" | "phone";
}) {
  return (
    <div className="dither" data-tone={tone} data-anchor={anchor} aria-hidden="true">
      <span className="layer" />
      <span className="layer" />
      <span className="layer" />
      <span className="layer" />
    </div>
  );
}

export function LogoTile({
  name,
  logo,
  mark,
  size = "md",
}: {
  name: string;
  logo?: string;
  mark?: string;
  size?: "md" | "lg";
}) {
  return (
    <div className="logo-tile" data-size={size}>
      {logo && <img src={logo} alt="" width={28} height={28} />}
      {mark && <Icon name={mark} />}
      <span>{name}</span>
    </div>
  );
}

export function TrustItem({ icon, title, text }: { icon: string; title: string; text: string }) {
  return (
    <div className="trust">
      <span className="icon-box">
        <Icon name={icon} />
      </span>
      <div>
        <h3>{title}</h3>
        <p>{text}</p>
      </div>
    </div>
  );
}
