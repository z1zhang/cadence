import { useEffect, useMemo, useState } from "react";
import { format, isValid, parse } from "date-fns";
import { useTranslation } from "react-i18next";
import { CalendarIcon, XIcon } from "lucide-react";
import type { DateRange } from "react-day-picker";
import { enUS, zhCN } from "react-day-picker/locale";

import { Button } from "@/components/ui/button";
import { Calendar } from "@/components/ui/calendar";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { cn } from "@/lib/util";

export type DateRangeValue = { start?: string; end?: string };

function parseDay(value?: string) {
  if (!value) return undefined;
  const parsed = parse(value, "yyyy-MM-dd", new Date());
  return isValid(parsed) ? parsed : undefined;
}

/**
 * One-field date range control backed by the same Calendar as DatePicker.
 * The first click chooses the start, the second chooses the end; a completed
 * range closes the popover. The value stays as canonical "yyyy-MM-dd" strings
 * so existing form schemas can keep their separate start/end fields.
 */
export function DateRangePicker({
  id,
  value,
  onChange,
  placeholder,
  disabled,
  clearable = true,
  className,
  "aria-invalid": invalid,
}: {
  id?: string;
  value: DateRangeValue;
  onChange: (value: DateRangeValue) => void;
  placeholder?: string;
  disabled?: boolean;
  /** Show the inline clear affordance (default true). */
  clearable?: boolean;
  className?: string;
  "aria-invalid"?: boolean;
}) {
  const { t, i18n } = useTranslation();
  const [open, setOpen] = useState(false);
  const [twoMonths, setTwoMonths] = useState(false);
  const locale = i18n.language === "zh" ? zhCN : enUS;
  const start = parseDay(value.start);
  const end = parseDay(value.end);
  const selected: DateRange | undefined =
    start || end ? { from: start ?? end, to: start && end ? end : undefined } : undefined;
  const hasValue = !!start || !!end;

  useEffect(() => {
    const media = window.matchMedia("(min-width: 640px)");
    const update = () => setTwoMonths(media.matches);
    update();
    media.addEventListener("change", update);
    return () => media.removeEventListener("change", update);
  }, []);

  const startMonth = useMemo(() => new Date(new Date().getFullYear() - 100, 0, 1), []);
  const endMonth = useMemo(() => new Date(new Date().getFullYear() + 10, 11, 31), []);

  const label =
    start && end
      ? `${format(start, "yyyy-MM-dd")} – ${format(end, "yyyy-MM-dd")}`
      : start
        ? `${format(start, "yyyy-MM-dd")} – …`
        : end
          ? `… – ${format(end, "yyyy-MM-dd")}`
          : placeholder;

  return (
    <Popover open={open && !disabled} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          id={id}
          type="button"
          variant="outline"
          disabled={disabled}
          className={cn(
            "w-full justify-between gap-2 px-2 font-normal sm:w-72",
            !hasValue && "text-muted-foreground font-normal",
            invalid && "border-destructive",
            className,
          )}
        >
          <span className="flex min-w-0 items-center gap-1.5">
            <CalendarIcon className="text-muted-foreground size-4 shrink-0" aria-hidden />
            <span className="truncate">{label}</span>
          </span>
          {hasValue && clearable && !disabled && (
            <span
              role="button"
              aria-label={t("common.clearDateRange")}
              className="hover:bg-accent hover:text-foreground flex size-5 shrink-0 items-center justify-center rounded-md"
              onClick={(event) => {
                event.stopPropagation();
                onChange({});
                setOpen(false);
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
          mode="range"
          locale={locale}
          selected={selected}
          defaultMonth={start ?? end ?? new Date()}
          captionLayout="dropdown"
          startMonth={startMonth}
          endMonth={endMonth}
          reverseYears
          numberOfMonths={twoMonths ? 2 : 1}
          min={2}
          onSelect={(range) => {
            const nextStart = range?.from ? format(range.from, "yyyy-MM-dd") : undefined;
            const nextEnd = range?.to ? format(range.to, "yyyy-MM-dd") : undefined;
            onChange({ start: nextStart, end: nextEnd });
            if (nextStart && nextEnd) setOpen(false);
          }}
        />
      </PopoverContent>
    </Popover>
  );
}
