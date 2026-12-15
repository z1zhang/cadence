import { useMemo, useState } from "react";
import { format, parse, isValid } from "date-fns";
import { useTranslation } from "react-i18next";
import { CalendarIcon, XIcon } from "lucide-react";
import { enUS, zhCN } from "react-day-picker/locale";

import { Button } from "@/components/ui/button";
import { Calendar } from "@/components/ui/calendar";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { cn } from "@/lib/util";

// DatePicker is the blueprint-mandated UI date field (no raw
// <input type="date">). Value is the canonical "yyyy-MM-dd" string.
// Selecting the already-selected day (or the inline X) clears it —
// pass clearable={false} for required fields, where clearing is
// meaningless.

type DatePickerProps = {
  id?: string;
  value?: string;
  onChange: (value: string | undefined) => void;
  placeholder?: string;
  disabled?: boolean;
  /** Show the inline clear affordance (default true). */
  clearable?: boolean;
  "aria-invalid"?: boolean;
  className?: string;
};

export function DatePicker({
  id,
  value,
  onChange,
  placeholder,
  disabled,
  clearable = true,
  className,
  ...rest
}: DatePickerProps) {
  const { i18n } = useTranslation();
  const [open, setOpen] = useState(false);

  const locale = i18n.language === "zh" ? zhCN : enUS;
  const parsed = value ? parse(value, "yyyy-MM-dd", new Date()) : undefined;
  const selected = parsed && isValid(parsed) ? parsed : undefined;
  // Range for the year / month dropdowns: a century back and ten years
  // ahead covers purchase / payment dates as well as warranties and future
  // renewals.
  const startMonth = useMemo(() => new Date(new Date().getFullYear() - 100, 0, 1), []);
  const endMonth = useMemo(() => new Date(new Date().getFullYear() + 10, 11, 31), []);

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          id={id}
          type="button"
          variant="outline"
          disabled={disabled}
          className={cn(
            // Keep date fields the same width across forms on desktop; on
            // narrow layouts let them fill their grid column instead of
            // overflowing it.
            // Compact gaps/padding leave room for the clear button without
            // truncating the selected yyyy-MM-dd value.
            "w-full max-w-full justify-between gap-1.5 px-2 font-normal has-[>svg]:px-2 sm:w-36",
            !selected && "text-muted-foreground font-normal",
            rest["aria-invalid"] && "border-destructive",
            className,
          )}
        >
          <span className="flex min-w-0 items-center gap-1.5">
            <CalendarIcon className="text-muted-foreground size-4 shrink-0" aria-hidden />
            <span className="truncate">
              {selected ? format(selected, "yyyy-MM-dd") : placeholder}
            </span>
          </span>
          {selected && clearable && !disabled && (
            // Inside the trigger: stopPropagation keeps the popover
            // closed while clearing.
            <span
              role="button"
              aria-label="Clear date"
              className="hover:bg-accent hover:text-foreground -mr-1.5 flex size-5 shrink-0 items-center justify-center rounded-md"
              onClick={(e) => {
                e.stopPropagation();
                onChange(undefined);
              }}
            >
              <XIcon className="text-muted-foreground size-3.5" aria-hidden />
            </span>
          )}
        </Button>
      </PopoverTrigger>
      <PopoverContent
        className="w-auto p-0 data-[state=open]:animate-none data-[state=closed]:animate-none"
        align="start"
      >
        <Calendar
          mode="single"
          locale={locale}
          selected={selected}
          defaultMonth={selected ?? new Date()}
          captionLayout="dropdown"
          startMonth={startMonth}
          endMonth={endMonth}
          reverseYears
          onSelect={(date) => {
            onChange(date ? format(date, "yyyy-MM-dd") : undefined);
            if (date) setOpen(false);
          }}
        />
      </PopoverContent>
    </Popover>
  );
}
