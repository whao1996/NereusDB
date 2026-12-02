import type { ReactNode } from "react";

interface IconProps {
  size?: number;
  className?: string;
}

function Svg({ size = 14, className, children }: IconProps & { children: ReactNode }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.8}
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
      aria-hidden="true"
    >
      {children}
    </svg>
  );
}

export function IconRefresh(props: IconProps) {
  return (
    <Svg {...props}>
      <path d="M20 11a8 8 0 10-2.3 5.7" />
      <path d="M20 4v7h-7" />
    </Svg>
  );
}

export function IconView(props: IconProps) {
  return (
    <Svg {...props}>
      <path d="M2 12s3.6-6 10-6 10 6 10 6-3.6 6-10 6-10-6-10-6z" />
      <circle cx="12" cy="12" r="2.5" />
    </Svg>
  );
}

export function IconKey(props: IconProps) {
  return (
    <Svg {...props}>
      <circle cx="8" cy="15" r="4" />
      <path d="M11 12l8-8 3 3-3 3-2-2" />
    </Svg>
  );
}

export function IconFolder(props: IconProps) {
  return (
    <Svg {...props}>
      <path d="M3 6a2 2 0 012-2h4l2 2h8a2 2 0 012 2v10a2 2 0 01-2 2H5a2 2 0 01-2-2V6z" />
    </Svg>
  );
}

export function IconProcedure(props: IconProps) {
  return (
    <Svg {...props}>
      <path d="M7 4H5a1 1 0 00-1 1v4l-2 3 2 3v4a1 1 0 001 1h2" />
      <path d="M17 4h2a1 1 0 011 1v4l2 3-2 3v4a1 1 0 01-1 1h-2" />
    </Svg>
  );
}

export function IconFunction(props: IconProps) {
  return (
    <Svg {...props}>
      <path d="M9 4h2.5a1.5 1.5 0 011.5 1.5V17" />
      <path d="M6 9h8" />
      <path d="M13 13h5" />
      <path d="M18 13c0 3-1 5-4 5.5" />
    </Svg>
  );
}

export function IconTrigger(props: IconProps) {
  return (
    <Svg {...props}>
      <path d="M13 2L4 14h7l-1 8 9-12h-7l1-8z" />
    </Svg>
  );
}

export function IconEvent(props: IconProps) {
  return (
    <Svg {...props}>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 7v5l3 3" />
    </Svg>
  );
}
