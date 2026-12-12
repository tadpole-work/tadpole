export type MascotState = "idle" | "searching" | "found";
export type MascotSize = "xs" | "sm" | "md" | "lg";

export function Mascot({
  state = "idle",
  size = "sm",
  still = false,
  ripples = true,
  label = "tadpole",
}: {
  state?: MascotState;
  size?: MascotSize;
  still?: boolean;
  ripples?: boolean;
  label?: string;
}) {
  return (
    <span
      className="mascot"
      data-state={state}
      data-size={size}
      data-still={still}
      {...(label ? { role: "img", "aria-label": label } : { "aria-hidden": true })}
    >
      <svg viewBox="0 0 120 80" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
        {ripples ? (
          <g className="ripples">
            <path d="M14 24 Q4 40 14 56" strokeWidth="3" />
            <path d="M4 18 Q-8 40 4 62" strokeWidth="2.5" opacity=".55" />
          </g>
        ) : null}
        <g className="swimmer">
          <path className="tail" d="M50 31 C38 28 32 45 18 39 C11 36 7 41 11 44 C26 54 36 41 50 50 Z" />
          <ellipse className="head" cx="74" cy="40" rx="30" ry="25" />
          <circle className="eye-white" cx="83" cy="30" r="5.6" />
          <circle className="eye-white" cx="96" cy="33" r="5" />
          <g className="pupils">
            <circle cx="84.2" cy="30" r="2.7" />
            <circle cx="97.1" cy="33" r="2.5" />
          </g>
        </g>
        <g className="thought" strokeWidth="2.4">
          <circle cx="104" cy="9" r="5.5" />
          <circle cx="95" cy="15" r="2.4" />
        </g>
      </svg>
    </span>
  );
}

export function Logo({ size = "md" }: { size?: "sm" | "md" }) {
  return (
    <a className="logo" data-size={size} href="/">
      <Mascot size="xs" still label="" />
      <span>tadpole</span>
    </a>
  );
}
