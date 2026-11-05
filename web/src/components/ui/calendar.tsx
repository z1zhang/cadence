import * as React from "react";
import { ChevronLeftIcon, ChevronRightIcon } from "lucide-react";
import { DayPicker } from "react-day-picker";

import { cn } from "@/lib/utils";

// Calendar wraps react-day-picker v9 in the project's shadcn-style
// tokens (frontend-design-blueprint: UI components come from the
// component library, never raw HTML inputs).

function Calendar({
  className,
  classNames,
  showOutsideDays = true,
  ...props
}: React.ComponentProps<typeof DayPicker>) {
  return (
    <DayPicker
      showOutsideDays={showOutsideDays}
      className={cn("bg-popover text-popover-foreground p-3", className)}
      classNames={{
        months: "flex flex-col gap-2 sm:flex-row",
        month: "flex flex-col gap-4",
        month_caption: "flex w-full items-center justify-center pt-1",
        caption_label: "text-sm font-medium",
        nav: "absolute inset-x-3 top-3 flex items-center justify-between",
        button_previous: "flex size-7 items-center justify-center rounded-md border border-transparent transition-colors hover:bg-accent",
        button_next: "flex size-7 items-center justify-center rounded-md border border-transparent transition-colors hover:bg-accent",
        month_grid: "w-full border-collapse space-y-1",
        weekdays: "flex",
        weekday: "text-muted-foreground w-9 text-[0.8rem] font-medium",
        week: "mt-2 flex w-full",
        day: "relative size-9 p-0 text-sm aria-selected:opacity-100",
        day_button: "flex size-9 items-center justify-center rounded-md transition-colors hover:bg-accent",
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
          ) : (
            <ChevronRightIcon className="size-4" aria-hidden />
          ),
      }}
      {...props}
    />
  );
}

export { Calendar };
