import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

/** Standard page hero: title, description, trailing actions. */
export function PageHeader({ className, ...props }: { className?: string } & React.ComponentProps<"div">) {
  return (
    <div
      className={cn("flex flex-wrap items-end justify-between gap-4", className)}
      {...props}
    />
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
