import * as React from "react";

import { cn } from "@/lib/utils";

/**
 * Table with frozen first/last columns (blueprint §7): the outer shell
 * clips rounded corners; sticky cells keep an opaque blended background
 * so scrolling content does not bleed through; shadow gradients appear
 * on the sticky edges when content is actually clipped.
 */
function Table({ className, ...props }: React.ComponentProps<"table">) {
  return (
    <div
      data-slot="table-container"
      className="relative w-full overflow-x-auto overflow-y-visible"
    >
      <table
        data-slot="table"
        className={cn("w-full caption-bottom text-sm", className)}
        {...props}
      />
    </div>
  );
}

function TableHeader({ className, ...props }: React.ComponentProps<"thead">) {
  return (
    <thead
      data-slot="table-header"
      className={cn("bg-card [&_tr]:border-b [&_tr]:hover:bg-transparent", className)}
      {...props}
    />
  );
}

function TableBody({ className, ...props }: React.ComponentProps<"tbody">) {
  return (
    <tbody
      data-slot="table-body"
      className={cn("[&_tr:last-child]:border-0", className)}
      {...props}
    />
  );
}

function TableRow({ className, ...props }: React.ComponentProps<"tr">) {
  return (
    <tr
      data-slot="table-row"
      data-group="row"
      className={cn(
        "group border-b transition-colors hover:bg-muted/50 data-[state=selected]:bg-muted",
        className,
      )}
      {...props}
    />
  );
}

function TableHead({ className, ...props }: React.ComponentProps<"th">) {
  return (
    <th
      data-slot="table-head"
      className={cn(
        "text-muted-foreground h-10 px-3 text-left align-middle font-medium whitespace-nowrap",
        className,
      )}
      {...props}
    />
  );
}

function TableCell({ className, ...props }: React.ComponentProps<"td">) {
  return (
    <td
      data-slot="table-cell"
      className={cn("px-3 py-2 align-middle whitespace-nowrap", className)}
      {...props}
    />
  );
}

/** Sticky first column cell (must sit inside a TableRow). */
function TableStickyCell({ className, corner, ...props }: React.ComponentProps<"td"> & {
  corner?: "tl" | "bl";
}) {
  return (
    <td
      className={cn(
        "bg-card sticky left-0 z-10",
        "group-hover:bg-[color-mix(in_oklab,var(--color-muted)_50%,var(--color-card))]",
        "group-data-[head=true]:bg-card group-data-[head=true]:group-hover:bg-card",
        corner === "tl" && "rounded-tl-lg",
        corner === "bl" && "rounded-bl-lg",
        "px-3 py-2 align-middle whitespace-nowrap",
        className,
      )}
      {...props}
    />
  );
}

/** Sticky last column cell for row actions. */
function TableActionCell({ className, corner, ...props }: React.ComponentProps<"td"> & {
  corner?: "tr" | "br";
}) {
  return (
    <td
      className={cn(
        "bg-card sticky right-0 z-10 text-right",
        "group-hover:bg-[color-mix(in_oklab,var(--color-muted)_50%,var(--color-card))]",
        "group-data-[head=true]:bg-card group-data-[head=true]:group-hover:bg-card",
        corner === "tr" && "rounded-tr-lg",
        corner === "br" && "rounded-br-lg",
        "px-3 py-2 align-middle whitespace-nowrap",
        className,
      )}
      {...props}
    />
  );
}

export {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
  TableStickyCell,
  TableActionCell,
};
