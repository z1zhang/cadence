import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

/** Standard page hero (blueprint §6): title + description + actions. */
export function PageHeader({
  title,
  description,
  actions,
  titleAction,
  className,
}: {
  title: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
  titleAction?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn("border-b pb-4", className)}>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
          <div>
            <h1 className="text-lg font-semibold tracking-tight">{title}</h1>
            {description && (
              <p className="text-muted-foreground mt-0.5 text-sm">{description}</p>
            )}
          </div>
          {titleAction}
        </div>
        {actions && <div className="flex items-center gap-2">{actions}</div>}
      </div>
    </div>
  );
}

export function PageHeaderContent({
  title,
  description,
}: {
  title: ReactNode;
  description?: ReactNode;
}) {
  return (
    <div className="flex flex-col gap-1">
      <h1 className="text-2xl font-semibold tracking-tight">{title}</h1>
      {description && <p className="text-muted-foreground text-sm">{description}</p>}
    </div>
  );
}
