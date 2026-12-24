import type { ReactNode } from "react";

interface ChartFrameProps {
  title: string;
  description: string;
  children: ReactNode;
  controls?: ReactNode;
}

export function ChartFrame({ title, description, children, controls }: ChartFrameProps) {
  return (
    <figure className="chart-frame">
      <figcaption>
        <strong>{title}</strong>
        {controls}
      </figcaption>
      <div className="chart-box" role="img" aria-label={`${title}. ${description}`}>
        {children}
      </div>
    </figure>
  );
}
