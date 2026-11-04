import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

/** Centered empty placeholder for tables and lists. */
export function EmptyState({
  icon,
  title,
  description,
  action,
  className,
}: {
  icon?: ReactNode;
  title: ReactNode;
  description?: ReactNode;
  action?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn("flex flex-col items-center justify-center gap-2 px-6 py-16 text-center", className)}>
      {icon && <div className="text-muted-foreground/60 [&_svg]:size-8">{icon}</div>}
      <div className="text-sm font-medium">{title}</div>
      {description && <p className="text-muted-foreground max-w-sm text-sm">{description}</p>}
      {action && <div className="mt-2">{action}</div>}
    </div>
  );
}
