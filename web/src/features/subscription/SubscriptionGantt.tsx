import { useMemo } from "react";
import {
  addDays,
  addMonths,
  differenceInCalendarDays,
  differenceInCalendarMonths,
  format,
  isValid,
  max,
  min,
  parseISO,
  startOfDay,
  startOfMonth,
  subMonths,
} from "date-fns";
import { useTranslation } from "react-i18next";

import type { Subscription } from "@/lib/api-client";
import { EntityIcon } from "@/components/data-display/EntityIcon";
import { MoneyDisplay } from "@/components/data-display/money";
import { SubscriptionStatusBadge } from "@/components/data-display/StatusBadge";
import { cn } from "@/lib/util";

const LABEL_WIDTH = 280;
const MONTH_WIDTH = 88;
const MIN_MONTHS = 12;
const MAX_FUTURE_PERIODS = 12;

type GanttBar = {
  start: Date;
  end: Date;
  future: boolean;
  permanent: boolean;
};

/** Parse the date portion as a local date so month-day arithmetic is stable. */
function localDate(value?: string | null): Date | null {
  if (!value) return null;
  const match = /^(\d{4}-\d{2}-\d{2})/.exec(value);
  if (!match) return null;
  const date = parseISO(match[1]);
  return isValid(date) ? date : null;
}

function occurrence(
  anchor: Date,
  unit: Subscription["billing_unit"],
  interval: number,
  k: number,
): Date {
  switch (unit) {
    case "day":
      return addDays(anchor, k * interval);
    case "week":
      return addDays(anchor, 7 * k * interval);
    case "month":
      return addMonths(anchor, k * interval);
    case "year":
      return addMonths(anchor, 12 * k * interval);
  }
}

function occurrenceIndex(
  anchor: Date,
  unit: Subscription["billing_unit"],
  interval: number,
  date: Date,
): number {
  const monthUnit = unit === "month" || unit === "year";
  const diff = monthUnit
    ? differenceInCalendarMonths(date, anchor)
    : differenceInCalendarDays(date, anchor);
  const step =
    unit === "day"
      ? interval
      : unit === "week"
        ? 7 * interval
        : unit === "month"
          ? interval
          : 12 * interval;
  return Math.round(diff / step);
}

function barsForSubscription(
  subscription: Subscription,
  chartStart: Date,
  chartEnd: Date,
): GanttBar[] {
  if (subscription.permanent) {
    const start = localDate(subscription.start_date) ?? chartStart;
    return [{ start, end: chartEnd, future: false, permanent: true }];
  }

  const bars: GanttBar[] = [];
  const currentStart = localDate(subscription.current_period_start);
  const currentEnd = localDate(subscription.current_period_end);
  if (currentStart && currentEnd && currentEnd > currentStart) {
    bars.push({ start: currentStart, end: currentEnd, future: false, permanent: false });
  }

  const canProject =
    subscription.auto_renew &&
    !subscription.cancel_at_period_end &&
    (subscription.status === "active" || subscription.status === "trial") &&
    subscription.billing_interval > 0;
  const anchor = localDate(subscription.anchor_date) ?? localDate(subscription.start_date);
  if (!canProject || !anchor || !currentEnd) return bars;

  const index = occurrenceIndex(
    anchor,
    subscription.billing_unit,
    subscription.billing_interval,
    currentEnd,
  );
  let periodStart = currentEnd;
  for (let i = 0; i < MAX_FUTURE_PERIODS && periodStart < chartEnd; i++) {
    const periodEnd = occurrence(
      anchor,
      subscription.billing_unit,
      subscription.billing_interval,
      index + i + 1,
    );
    if (periodEnd <= periodStart) break;
    bars.push({ start: periodStart, end: periodEnd, future: true, permanent: false });
    periodStart = periodEnd;
  }
  return bars;
}

/**
 * Subscription lifecycle/billing-period timeline. The left column stays
 * pinned while the month grid scrolls horizontally.
 */
export function SubscriptionGantt({
  subscriptions,
  onSelect,
}: {
  subscriptions: Subscription[];
  onSelect: (id: string) => void;
}) {
  const { t, i18n } = useTranslation();

  const chart = useMemo(() => {
    const today = startOfDay(new Date());
    const starts: Date[] = [today];
    const ends: Date[] = [today];
    let hasOngoing = false;

    for (const subscription of subscriptions) {
      if (subscription.permanent) {
        hasOngoing = true;
        const start = localDate(subscription.start_date);
        if (start && start > today) ends.push(start);
        continue;
      }
      if (subscription.status === "active" || subscription.status === "trial") {
        hasOngoing = true;
      }
      const start = localDate(subscription.current_period_start);
      const end = localDate(subscription.current_period_end);
      if (start) starts.push(start);
      if (end) ends.push(end);
    }

    if (hasOngoing) ends.push(addMonths(today, MIN_MONTHS));

    const start = startOfMonth(subMonths(min(starts), 1));
    let end = startOfMonth(addMonths(max(ends), 1));
    if (differenceInCalendarMonths(end, start) < MIN_MONTHS) {
      end = addMonths(start, MIN_MONTHS);
    }

    const months: Date[] = [];
    for (let month = start; month < end; month = addMonths(month, 1)) {
      months.push(month);
    }
    const totalMs = end.getTime() - start.getTime();
    return {
      today,
      start,
      end,
      months,
      totalMs,
      pct: (date: Date) => ((date.getTime() - start.getTime()) / totalMs) * 100,
      todayPct: ((today.getTime() - start.getTime()) / totalMs) * 100,
    };
  }, [subscriptions]);

  const monthFormatter = useMemo(
    () => new Intl.DateTimeFormat(i18n.language, { month: "short" }),
    [i18n.language],
  );
  const timelineWidth = chart.months.length * MONTH_WIDTH;
  const todayInRange = chart.today >= chart.start && chart.today < chart.end;

  return (
    <div className="flex flex-col gap-2">
      <div className="text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 text-xs">
        <span className="flex items-center gap-1.5">
          <span className="border-primary/60 bg-primary/20 h-2.5 w-5 rounded-full border" />
          {t("subscriptions.gantt.currentPeriod")}
        </span>
        <span className="flex items-center gap-1.5">
          <span className="border-primary/40 bg-primary/10 h-2.5 w-5 rounded-full border border-dashed" />
          {t("subscriptions.gantt.futurePeriod")}
        </span>
        <span className="flex items-center gap-1.5">
          <span className="border-sky-500/50 bg-sky-500/15 h-2.5 w-5 rounded-full border" />
          {t("subscriptions.gantt.permanent")}
        </span>
        {todayInRange ? (
          <span className="flex items-center gap-1.5">
            <span className="bg-primary/60 h-3.5 w-px" />
            {t("subscriptions.gantt.today")}
          </span>
        ) : null}
      </div>

      <div className="overflow-x-auto rounded-lg border">
        <div className="min-w-max">
          <div className="bg-muted flex border-b">
            <div
              className="bg-muted text-muted-foreground sticky left-0 z-30 flex h-12 shrink-0 items-center border-r px-3 text-xs font-medium"
              style={{ width: LABEL_WIDTH }}
            >
              {t("subscriptions.gantt.service")}
            </div>
            <div className="relative flex h-12" style={{ width: timelineWidth }}>
              {chart.months.map((month) => (
                <div
                  key={month.toISOString()}
                  className="flex shrink-0 flex-col items-center justify-center border-r last:border-r-0"
                  style={{ width: MONTH_WIDTH }}
                >
                  <span className="text-xs font-medium">{monthFormatter.format(month)}</span>
                  <span className="text-muted-foreground text-[10px] tabular-nums">
                    {month.getFullYear()}
                  </span>
                </div>
              ))}
              {todayInRange ? (
                <div
                  className="bg-primary/60 pointer-events-none absolute inset-y-0 z-10 w-px"
                  style={{ left: `${chart.todayPct}%` }}
                />
              ) : null}
            </div>
          </div>

          {subscriptions.map((subscription) => {
            const bars = barsForSubscription(subscription, chart.start, chart.end);
            const cycleLabel = subscription.permanent
              ? t("cycle.permanent")
              : subscription.billing_interval === 1
                ? t(`cycle.${subscription.billing_unit}`)
                : t("cycle.every", {
                    interval: subscription.billing_interval,
                    unit: t(`unit.${subscription.billing_unit}`, {
                      count: subscription.billing_interval,
                    }),
                  });

            return (
              <div key={subscription.id} className="flex border-b last:border-b-0">
                <button
                  type="button"
                  onClick={() => onSelect(subscription.id)}
                  className="bg-background hover:bg-muted/40 sticky left-0 z-20 flex h-16 shrink-0 items-center gap-2 border-r px-3 text-left transition-colors"
                  style={{ width: LABEL_WIDTH }}
                >
                  <EntityIcon src={subscription.logo_url} className="size-7 shrink-0" />
                  <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <span className="flex min-w-0 items-center gap-1.5">
                      <span className="truncate text-sm font-medium">{subscription.name}</span>
                      <SubscriptionStatusBadge status={subscription.status} />
                    </span>
                    <span className="text-muted-foreground flex items-center gap-1 text-xs">
                      <MoneyDisplay amount={subscription.amount} currency={subscription.currency} />
                      <span aria-hidden>·</span>
                      <span className="truncate">{cycleLabel}</span>
                    </span>
                  </span>
                </button>

                <div
                  className="relative h-16 shrink-0"
                  style={{ width: timelineWidth }}
                >
                  <div className="pointer-events-none absolute inset-0 flex">
                    {chart.months.map((month) => (
                      <div
                        key={month.toISOString()}
                        className="border-border/60 shrink-0 border-r last:border-r-0"
                        style={{ width: MONTH_WIDTH }}
                      />
                    ))}
                  </div>
                  {todayInRange ? (
                    <div
                      className="bg-primary/40 pointer-events-none absolute inset-y-0 z-10 w-px"
                      style={{ left: `${chart.todayPct}%` }}
                    />
                  ) : null}

                  {bars.map((bar, index) => {
                    const clippedStart = bar.start < chart.start ? chart.start : bar.start;
                    const clippedEnd = bar.end > chart.end ? chart.end : bar.end;
                    if (clippedEnd <= clippedStart) return null;
                    const left = chart.pct(clippedStart);
                    const width = chart.pct(clippedEnd) - left;
                    if (width <= 0) return null;

                    const periodLabel = bar.permanent
                      ? t("subscriptions.gantt.permanent")
                      : `${bar.future ? t("subscriptions.gantt.futurePeriod") : t("subscriptions.gantt.currentPeriod")} · ${format(bar.start, "yyyy-MM-dd")} → ${format(bar.end, "yyyy-MM-dd")}`;
                    const barClass = bar.permanent
                      ? "border-sky-500/50 bg-sky-500/15 text-sky-700 dark:text-sky-300"
                      : bar.future
                        ? "border-primary/40 bg-primary/10 text-muted-foreground border-dashed"
                        : subscription.status === "paused"
                          ? "border-amber-500/50 bg-amber-500/15 text-amber-700 dark:text-amber-300"
                          : subscription.status === "cancelled" ||
                              subscription.status === "expired"
                            ? "border-muted-foreground/30 bg-muted text-muted-foreground"
                            : "border-primary/60 bg-primary/20 text-foreground";

                    return (
                      <button
                        key={`${bar.start.toISOString()}-${index}`}
                        type="button"
                        onClick={() => onSelect(subscription.id)}
                        title={`${subscription.name} · ${periodLabel}`}
                        aria-label={`${subscription.name} · ${periodLabel}`}
                        className={cn(
                          "absolute top-1/2 z-20 flex h-7 -translate-y-1/2 items-center overflow-hidden rounded-full border px-2 text-left text-[11px] font-medium transition-[filter] hover:brightness-95",
                          barClass,
                        )}
                        style={{
                          left: `calc(${left}% + 1px)`,
                          width: `calc(${width}% - 2px)`,
                          minWidth: 4,
                        }}
                      >
                        <span className="truncate">
                          {bar.permanent ? t("subscriptions.gantt.permanent") : ""}
                        </span>
                      </button>
                    );
                  })}
                </div>
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}
