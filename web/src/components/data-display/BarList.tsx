import type { ReactNode } from "react";
import { Link } from "react-router";

import { cn } from "@/lib/util";

export type BarListItem = {
  key: string;
  name: string;
  value: number;
  display: ReactNode;
  description?: ReactNode;
  color?: string;
  icon?: ReactNode;
  href?: string;
};

/** Compact ranked horizontal bars (currencies, categories, ...). */
export function BarList({
  items,
  colorToken = "var(--color-chart-2)",
  emptyLabel = "—",
}: {
  items: BarListItem[];
  colorToken?: string;
  emptyLabel?: string;
}) {
  if (items.length === 0) {
    return <p className="text-muted-foreground text-sm">{emptyLabel}</p>;
  }

  const max = Math.max(...items.map((item) => item.value), 1);

  return (
    <div className="flex flex-col gap-3">
      {items.map((item) => {
        const width = Math.max(2, Math.min(100, (item.value / max) * 100));
        const content = (
          <>
            <div className="flex items-center gap-2 text-sm">
              {item.icon ? (
                <span className="text-muted-foreground flex size-4 shrink-0 items-center justify-center [&_svg]:size-3.5">
                  {item.icon}
                </span>
              ) : null}
              <span className="min-w-0 flex-1 truncate">{item.name}</span>
              <span className="text-muted-foreground shrink-0 text-xs tabular-nums">
                {item.display}
              </span>
            </div>
            {item.description ? (
              <div className="text-muted-foreground text-xs leading-snug">
                {item.description}
              </div>
            ) : null}
            <div className="bg-muted h-2 w-full overflow-hidden rounded-full">
              <div
                className="h-full rounded-full transition-[width]"
                style={{ width: `${width}%`, backgroundColor: item.color ?? colorToken }}
              />
            </div>
          </>
        );

        return item.href ? (
          <Link
            key={item.key}
            to={item.href}
            className={cn(
              "hover:text-foreground flex flex-col gap-1.5 rounded-md transition-colors",
            )}
          >
            {content}
          </Link>
        ) : (
          <div key={item.key} className="flex flex-col gap-1.5">
            {content}
          </div>
        );
      })}
    </div>
  );
}
