import type { ReactNode } from "react";

/** Circular progress gauge for a single 0..1 ratio. */
export function RadialProgress({
  value,
  caption,
  colorToken = "var(--color-chart-2)",
  size = 168,
}: {
  value: number;
  caption?: ReactNode;
  colorToken?: string;
  size?: number;
}) {
  const clamped = Math.max(0, Math.min(1, value));
  const radius = 46;
  const circumference = 2 * Math.PI * radius;

  return (
    <div className="flex items-center justify-center" style={{ minHeight: 200 }}>
      <div className="relative" style={{ width: size, height: size }}>
        <svg viewBox="0 0 120 120" className="size-full -rotate-90" aria-hidden>
          <circle cx="60" cy="60" r={radius} fill="none" stroke="var(--muted)" strokeWidth={10} />
          <circle
            cx="60"
            cy="60"
            r={radius}
            fill="none"
            stroke={colorToken}
            strokeWidth={10}
            strokeLinecap="round"
            strokeDasharray={circumference}
            strokeDashoffset={circumference * (1 - clamped)}
            className="transition-[stroke-dashoffset]"
          />
        </svg>
        <div className="absolute inset-0 flex flex-col items-center justify-center text-center">
          <span className="text-2xl font-semibold tabular-nums">{Math.round(clamped * 100)}%</span>
          {caption ? (
            <span className="text-muted-foreground mt-0.5 text-[11px]">{caption}</span>
          ) : null}
        </div>
      </div>
    </div>
  );
}
