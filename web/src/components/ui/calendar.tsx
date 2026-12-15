import * as React from "react";
import { ChevronDownIcon, ChevronLeftIcon, ChevronRightIcon } from "lucide-react";
import { DayPicker } from "react-day-picker";

import { cn } from "@/lib/utils";

// Calendar wraps react-day-picker in the project's shadcn-style tokens
// (frontend-design-blueprint: UI components come from the component
// library, never raw HTML inputs). Supports captionLayout="dropdown" for
// the year/month quick pickers.

function Calendar({
  className,
  classNames,
  showOutsideDays = true,
  captionLayout = "label",
  ...props
}: React.ComponentProps<typeof DayPicker>) {
  return (
    <DayPicker
      showOutsideDays={showOutsideDays}
      captionLayout={captionLayout}
      className={cn("bg-popover text-popover-foreground p-3", className)}
      classNames={{
        months: "relative flex flex-col gap-2 sm:flex-row",
        month: "flex flex-col gap-4",
        nav: "absolute inset-x-3 top-3 flex items-center justify-between",
        button_previous:
          "flex size-8 items-center justify-center rounded-md border border-transparent transition-colors hover:bg-accent aria-disabled:opacity-50",
        button_next:
          "flex size-8 items-center justify-center rounded-md border border-transparent transition-colors hover:bg-accent aria-disabled:opacity-50",
        month_caption: "flex h-9 w-full items-center justify-center px-9",
        caption_label:
          captionLayout === "label"
            ? "text-sm font-medium"
            : "flex h-8 items-center gap-1 rounded-md pr-1 pl-2 text-sm font-medium [&>svg]:size-3.5 [&>svg]:text-muted-foreground",
        dropdowns: "flex h-9 items-center justify-center gap-1.5 text-sm font-medium",
        dropdown_root:
          "relative rounded-md border border-input shadow-xs focus-within:border-ring focus-within:ring-ring/50 focus-within:ring-[3px]",
        dropdown: "absolute inset-0 bg-popover opacity-0",
        months_dropdown: "text-sm",
        years_dropdown: "text-sm",
        month_grid: "w-full border-collapse space-y-1",
        weekdays: "flex",
        weekday: "text-muted-foreground w-9 text-[0.8rem] font-medium",
        week: "mt-2 flex w-full",
        day: "relative size-9 p-0 text-sm aria-selected:opacity-100",
        day_button:
          "flex size-9 items-center justify-center rounded-md transition-colors hover:bg-accent",
        selected: "bg-primary text-primary-foreground rounded-md hover:bg-primary",
        today: "bg-accent text-accent-foreground rounded-md font-semibold",
        outside: "day-outside text-muted-foreground opacity-50",
        disabled: "opacity-50",
        range_middle: "rounded-none",
        ...classNames,
      }}
      components={{
        Chevron: ({ orientation }) =>
          orientation === "left" ? (
            <ChevronLeftIcon className="size-4" aria-hidden />
          ) : orientation === "right" ? (
            <ChevronRightIcon className="size-4" aria-hidden />
          ) : (
            <ChevronDownIcon className="size-4" aria-hidden />
          ),
      }}
      {...props}
    />
  );
}

export { Calendar };
