import { useState } from "react";
import { format, parse, isValid } from "date-fns";
import { useTranslation } from "react-i18next";
import { CalendarIcon, XIcon } from "lucide-react";
import { enUS, zhCN } from "react-day-picker/locale";

import { Button } from "@/components/ui/button";
import { Calendar } from "@/components/ui/calendar";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { cn } from "@/lib/utils";

// DatePicker is the blueprint-mandated UI date field (no raw
// <input type="date">). Value is the canonical "yyyy-MM-dd" string.
// Selecting the already-selected day (or the clear button) clears it.

type DatePickerProps = {
  id?: string;
  value?: string;
  onChange: (value: string | undefined) => void;
  placeholder?: string;
  disabled?: boolean;
  "aria-invalid"?: boolean;
  className?: string;
};

export function DatePicker({
  id,
  value,
  onChange,
  placeholder,
  disabled,
  className,
  ...rest
}: DatePickerProps) {
  const { i18n } = useTranslation();
  const [open, setOpen] = useState(false);

  const locale = i18n.language === "zh" ? zhCN : enUS;
  const parsed = value ? parse(value, "yyyy-MM-dd", new Date()) : undefined;
  const selected = parsed && isValid(parsed) ? parsed : undefined;

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <div className={cn("relative", className)}>
        <PopoverTrigger asChild>
          <Button
            id={id}
            type="button"
            variant="outline"
            disabled={disabled}
            className={cn(
              "w-full justify-start px-3 font-normal",
              !selected && "text-muted-foreground font-normal",
              rest["aria-invalid"] && "border-destructive",
            )}
          >
            <CalendarIcon className="text-muted-foreground size-4" aria-hidden />
            {selected ? format(selected, "yyyy-MM-dd") : placeholder}
          </Button>
        </PopoverTrigger>
        {selected && !disabled && (
          <button
            type="button"
            aria-label="Clear date"
            className="hover:bg-accent absolute inset-y-0 right-1 flex w-7 items-center justify-center rounded-sm"
            onClick={() => onChange(undefined)}
          >
            <XIcon className="text-muted-foreground size-3.5" aria-hidden />
          </button>
        )}
      </div>
      <PopoverContent className="w-auto p-0" align="start">
        <Calendar
          mode="single"
          locale={locale}
          selected={selected}
          onSelect={(date) => {
            onChange(date ? format(date, "yyyy-MM-dd") : undefined);
            if (date) setOpen(false);
          }}
        />
      </PopoverContent>
    </Popover>
  );
}
