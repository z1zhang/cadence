import type { ReactNode } from "react";
import { InboxIcon } from "lucide-react";

import { cn } from "@/lib/utils";

/** Centered empty placeholder for tables and lists. */
export function EmptyState({
  icon,
  title,
  description,
  action,
  bordered = true,
  className,
}: {
  icon?: ReactNode;
  title: ReactNode;
  description?: ReactNode;
  action?: ReactNode;
  bordered?: boolean;
  className?: string;
}) {
  return (
    <div
      className={cn(
        "flex flex-col items-center justify-center gap-2 px-6 py-12 text-center",
        bordered && "rounded-lg border",
        className,
      )}
    >
      <div className="bg-muted flex size-10 items-center justify-center rounded-full [&_svg]:size-5">
        {icon ?? <InboxIcon />}
      </div>
      <div className="text-sm font-medium">{title}</div>
      {description && (
        <p className="text-muted-foreground max-w-sm text-sm">{description}</p>
      )}
      {action && <div className="mt-2">{action}</div>}
    </div>
  );
}
