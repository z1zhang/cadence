import * as React from "react";
import { ChevronDownIcon, ChevronLeftIcon, ChevronRightIcon } from "lucide-react";
import { DayPicker, type DropdownProps } from "react-day-picker";

import { cn } from "@/lib/util";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

// Calendar wraps react-day-picker in the project's shadcn-style tokens
// (frontend-design-blueprint: UI components come from the component
// library, never raw HTML inputs). Supports captionLayout="dropdown" for
// the year/month quick pickers.

/** Month / year caption dropdown drawn with the app's shadcn Select. */
function CalendarDropdown({
  options,
  value,
  onChange,
  disabled,
  "aria-label": ariaLabel,
}: DropdownProps) {
  return (
    <Select
      value={value === undefined ? undefined : String(value)}
      onValueChange={(next) => {
        // react-day-picker's handlers read event.target.value, so emulate the
        // native select's change event.
        onChange?.({
          target: { value: next },
        } as unknown as React.ChangeEvent<HTMLSelectElement>);
      }}
      disabled={disabled}
    >
      <SelectTrigger
        aria-label={ariaLabel}
        className="h-8 w-auto min-w-[5rem] gap-1.5 px-2.5 text-sm font-medium"
      >
        <SelectValue />
      </SelectTrigger>
      <SelectContent className="max-h-72 data-[state=open]:animate-none data-[state=closed]:animate-none">
        {options?.map((option) => (
          <SelectItem key={option.value} value={String(option.value)} disabled={option.disabled}>
            {option.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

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
        // The nav overlays the caption; keep its empty middle click-through
        // so it cannot steal clicks from the month/year selects.
        nav: "pointer-events-none absolute inset-x-0 top-0 flex h-9 items-center justify-between",
        button_previous:
          "pointer-events-auto flex size-8 items-center justify-center rounded-md border border-transparent transition-colors hover:bg-accent aria-disabled:opacity-50",
        button_next:
          "pointer-events-auto flex size-8 items-center justify-center rounded-md border border-transparent transition-colors hover:bg-accent aria-disabled:opacity-50",
        month_caption: "flex h-9 w-full items-center justify-center px-9",
        caption_label: "text-sm font-medium",
        dropdowns: "relative z-10 flex h-9 items-center justify-center gap-1.5 text-sm font-medium",
        months_dropdown: "text-sm",
        years_dropdown: "text-sm",
        month_grid: "w-full border-collapse space-y-1",
        weekdays: "flex",
        weekday: "text-muted-foreground w-9 text-[0.8rem] font-medium",
        week: "mt-2 flex w-full",
        day: "relative size-9 p-0 text-sm aria-selected:opacity-100",
        day_button:
          "flex size-9 items-center justify-center rounded-md transition-colors hover:bg-accent",
        selected: "calendar-day-selected",
        range_start: "calendar-day-range-start",
        range_end: "calendar-day-range-end",
        range_middle: "calendar-day-range-middle",
        today: "bg-accent text-accent-foreground rounded-md font-semibold",
        outside: "day-outside text-muted-foreground opacity-50",
        disabled: "opacity-50",
        ...classNames,
      }}
      components={{
        Dropdown: CalendarDropdown,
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
