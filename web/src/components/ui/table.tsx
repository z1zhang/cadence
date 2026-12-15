import * as React from "react";

import { cn } from "@/lib/utils";

/**
 * Table with frozen first/last columns and runtime-measured edge
 * shadows (blueprint table spec):
 *
 *  - auto layout, no fixed widths, no truncation: the table keeps a
 *    min-w so narrow windows scroll horizontally instead of hiding
 *    columns;
 *  - first column sticks left, the actions column sticks right, with
 *    opaque backgrounds (transparent colors would let scrolled content
 *    bleed through and stack);
 *  - 16px gradient shadows appear on the STICKY columns' inner edges
 *    only when content is actually clipped underneath them — widths
 *    are measured at runtime, never hardcoded.
 */

interface ShadowState {
  left: boolean;
  right: boolean;
  leftEdge: number;
  rightEdge: number;
}

const NO_SHADOWS: ShadowState = { left: false, right: false, leftEdge: 0, rightEdge: 0 };

function Table({ className, ...props }: React.ComponentProps<"table">) {
  const wrapperRef = React.useRef<HTMLDivElement>(null);
  const scrollerRef = React.useRef<HTMLDivElement>(null);
  const [shadows, setShadows] = React.useState<ShadowState>(NO_SHADOWS);
  const shadowsRef = React.useRef<ShadowState>(NO_SHADOWS);

  React.useEffect(() => {
    const wrapper = wrapperRef.current;
    const scroller = scrollerRef.current;
    const table = scroller?.querySelector("table");
    if (!wrapper || !scroller || !table) return;

    // setIfChanged keeps scroll events (which fire every frame) from
    // re-rendering the table when nothing moved.
    const setIfChanged = (next: ShadowState) => {
      const prev = shadowsRef.current;
      if (
        prev.left === next.left &&
        prev.right === next.right &&
        prev.leftEdge === next.leftEdge &&
        prev.rightEdge === next.rightEdge
      ) {
        return;
      }
      shadowsRef.current = next;
      setShadows(next);
    };

    const measure = () => {
      // Any row with cells: its first/last cells are the frozen columns.
      const row = table.tBodies[0]?.rows[0] ?? table.tHead?.rows[0];
      if (!row || row.cells.length === 0) {
        setIfChanged(NO_SHADOWS);
        return;
      }
      const scrollerRect = scroller.getBoundingClientRect();
      const firstRect = row.cells[0].getBoundingClientRect();
      const lastRect = row.cells[row.cells.length - 1].getBoundingClientRect();

      // Horizontal clipping at all? (+1 absorbs subpixel rounding.)
      const clipped = scroller.scrollWidth > scroller.clientWidth + 1;

      // Left shadow: clipped AND scrolled AND the first column is
      // really stuck to the left edge (content slides under it).
      const left =
        clipped && scroller.scrollLeft > 0 && firstRect.left >= scrollerRect.left - 1;

      // Right shadow: clipped AND hidden content remains on the right
      // AND the last column is really stuck to the right edge.
      const right =
        clipped &&
        scroller.scrollLeft + scroller.clientWidth < scroller.scrollWidth - 1 &&
        lastRect.right <= scrollerRect.right + 1;

      // Shadows sit on the frozen columns' INNER edges: offset by their
      // measured widths, never hardcoded pixels.
      setIfChanged({
        left,
        right,
        leftEdge: firstRect.width,
        rightEdge: lastRect.width,
      });
    };

    measure();
    scroller.addEventListener("scroll", measure, { passive: true });
    const observer = new ResizeObserver(measure);
    observer.observe(wrapper);
    observer.observe(table);
    return () => {
      scroller.removeEventListener("scroll", measure);
      observer.disconnect();
    };
  }, []);

  return (
    <div ref={wrapperRef} data-slot="table-container" className="relative w-full">
      <div ref={scrollerRef} className="w-full overflow-x-auto">
        <table
          data-slot="table"
          className={cn("w-full min-w-[560px] caption-bottom text-sm", className)}
          {...props}
        />
      </div>

      {/* Frozen-column edge shadows: only while content is actually
          clipped underneath; above the sticky cells, never interactive. */}
      {shadows.left && (
        <div
          aria-hidden
          className="pointer-events-none absolute inset-y-0 left-0 z-30 w-4 bg-gradient-to-r from-foreground/15 to-transparent"
          style={{ left: shadows.leftEdge }}
        />
      )}
      {shadows.right && (
        <div
          aria-hidden
          className="pointer-events-none absolute inset-y-0 right-0 z-30 w-4 bg-gradient-to-l from-foreground/15 to-transparent"
          style={{ right: shadows.rightEdge }}
        />
      )}
    </div>
  );
}

function TableHeader({ className, ...props }: React.ComponentProps<"thead">) {
  return (
    <thead
      data-slot="table-header"
      className={cn(
        "bg-background [&_tr]:border-b [&_tr]:hover:bg-transparent",
        className,
      )}
      {...props}
    />
  );
}

function TableBody({ className, ...props }: React.ComponentProps<"tbody">) {
  return (
    <tbody
      data-slot="table-body"
      className={cn(
        "[&_tr:last-child]:border-0",
        // The first data column is a label, not a heading: keep its text
        // weight consistent across every table (headers stay bold).
        "[&>tr>:first-child]:font-normal [&>tr>:first-child_*]:font-normal",
        // Secondary data columns are supporting information and use the
        // muted tone; the first column carries the name/identity.
        "[&>tr>:not(:first-child):not([data-slot=table-action-cell])]:text-muted-foreground",
        className,
      )}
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
        "hover:bg-muted/50 data-[state=selected]:bg-muted group border-b transition-colors duration-150",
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
        "text-foreground h-10 px-3 text-left align-middle font-semibold whitespace-nowrap",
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

/** Sticky first-column cell (must sit inside a TableRow). Opaque
 *  background; the hover tint is an opaque color-mix so scrolled
 *  content never bleeds through or double-stacks. */
function TableStickyCell({ className, corner, ...props }: React.ComponentProps<"td"> & {
  corner?: "tl" | "bl";
}) {
  return (
    <td
      className={cn(
        "bg-background sticky left-0 z-10",
        "group-data-[head=true]:bg-background group-data-[head=true]:group-hover:bg-background group-data-[head=true]:text-foreground group-data-[head=true]:font-semibold",
        "group-hover:bg-[color-mix(in_oklab,var(--color-muted)_50%,var(--color-background))]",
        "group-data-[head=true]:z-20",
        corner === "tl" && "rounded-tl-lg",
        corner === "bl" && "rounded-bl-lg",
        "px-3 py-2 align-middle whitespace-nowrap",
        className,
      )}
      {...props}
    />
  );
}

/** Sticky last-column cell for row actions. */
function TableActionCell({ className, corner, ...props }: React.ComponentProps<"td"> & {
  corner?: "tr" | "br";
}) {
  return (
    <td
      data-slot="table-action-cell"
      className={cn(
        "bg-background sticky right-0 z-10 min-w-[108px] text-right",
        "group-data-[head=true]:bg-background group-data-[head=true]:group-hover:bg-background group-data-[head=true]:text-foreground group-data-[head=true]:font-semibold",
        "group-hover:bg-[color-mix(in_oklab,var(--color-muted)_50%,var(--color-background))]",
        "group-data-[head=true]:z-20",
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
