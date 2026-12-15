import { useEffect, useMemo, useRef } from "react";
import { useQuery } from "@tanstack/react-query";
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
import { fetchAllPayments } from "@/lib/payments";
import { EntityIcon } from "@/components/data-display/EntityIcon";
import { MoneyDisplay } from "@/components/data-display/money";
import { SubscriptionStatusBadge } from "@/components/data-display/StatusBadge";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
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
  billed: boolean;
  current: boolean;
  billCount?: number;
};

type BilledPeriod = {
  start: Date;
  end: Date;
  count: number;
};

function periodKey(start: Date, end: Date): string {
  return `${start.getTime()}|${end.getTime()}`;
}

function sortedBars(bars: Map<string, GanttBar>): GanttBar[] {
  return [...bars.values()].sort(
    (a, b) => a.start.getTime() - b.start.getTime() || a.end.getTime() - b.end.getTime(),
  );
}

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
  billedPeriods: Map<string, BilledPeriod> | undefined,
  chartStart: Date,
  chartEnd: Date,
): GanttBar[] {
  const bars = new Map<string, GanttBar>();
  if (subscription.permanent) {
    const start = localDate(subscription.start_date) ?? chartStart;
    bars.set(`permanent:${start.getTime()}`, {
      start,
      end: chartEnd,
      future: false,
      permanent: true,
      billed: false,
      current: false,
    });
  }
  for (const period of billedPeriods?.values() ?? []) {
    bars.set(periodKey(period.start, period.end), {
      start: period.start,
      end: period.end,
      future: false,
      permanent: false,
      billed: true,
      current: false,
      billCount: period.count,
    });
  }
  if (subscription.permanent) return sortedBars(bars);

  const currentStart = localDate(subscription.current_period_start);
  const currentEnd = localDate(subscription.current_period_end);
  if (currentStart && currentEnd && currentEnd > currentStart) {
    const key = periodKey(currentStart, currentEnd);
    const existing = bars.get(key);
    if (existing) {
      existing.current = true;
    } else {
      bars.set(key, {
        start: currentStart,
        end: currentEnd,
        future: false,
        permanent: false,
        billed: false,
        current: true,
      });
    }
  }

  const canProject =
    subscription.auto_renew &&
    !subscription.cancel_at_period_end &&
    (subscription.status === "active" || subscription.status === "trial") &&
    subscription.billing_interval > 0;
  const anchor = localDate(subscription.anchor_date) ?? localDate(subscription.start_date);
  if (!canProject || !anchor || !currentEnd) return sortedBars(bars);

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
    const key = periodKey(periodStart, periodEnd);
    if (!bars.has(key)) {
      bars.set(key, {
        start: periodStart,
        end: periodEnd,
        future: true,
        permanent: false,
        billed: false,
        current: false,
      });
    }
    periodStart = periodEnd;
  }
  return sortedBars(bars);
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
  const { data: paymentData } = useQuery({
    queryKey: ["payments", "gantt", "all"],
    enabled: subscriptions.length > 0,
    queryFn: () => fetchAllPayments(),
  });
  const allPayments = useMemo(() => paymentData?.payments ?? [], [paymentData]);
  const billedBySubscription = useMemo(() => {
    const visible = new Set(subscriptions.map((subscription) => subscription.id));
    const result = new Map<string, Map<string, BilledPeriod>>();
    for (const payment of allPayments) {
      if (!payment.subscription_id || !visible.has(payment.subscription_id)) continue;
      if (!payment.billing_period_start || !payment.billing_period_end) continue;
      const start = localDate(payment.billing_period_start);
      const end = localDate(payment.billing_period_end);
      if (!start || !end || end <= start) continue;
      let periods = result.get(payment.subscription_id);
      if (!periods) {
        periods = new Map<string, BilledPeriod>();
        result.set(payment.subscription_id, periods);
      }
      const key = periodKey(start, end);
      const existing = periods.get(key);
      if (existing) {
        existing.count += 1;
      } else {
        periods.set(key, { start, end, count: 1 });
      }
    }
    return result;
  }, [allPayments, subscriptions]);

  const chart = useMemo(() => {
    const today = startOfDay(new Date());
    const starts: Date[] = [today];
    const ends: Date[] = [today];
    let hasOngoing = false;

    for (const subscription of subscriptions) {
      const billed = billedBySubscription.get(subscription.id);
      if (billed) {
        for (const period of billed.values()) {
          starts.push(period.start);
          ends.push(period.end);
        }
      }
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
  }, [subscriptions, billedBySubscription]);

  const monthFormatter = useMemo(
    () => new Intl.DateTimeFormat(i18n.language, { month: "short" }),
    [i18n.language],
  );
  const timelineWidth = chart.months.length * MONTH_WIDTH;
  const todayInRange = chart.today >= chart.start && chart.today < chart.end;
  const scrollRef = useRef<HTMLDivElement>(null);

  // Historical bills can push the range years back; keep today centered on
  // first render and whenever the range changes.
  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const timelineWidth = chart.months.length * MONTH_WIDTH;
    const contentWidth = LABEL_WIDTH + timelineWidth;
    const visibleTimeline = Math.max(0, el.clientWidth - LABEL_WIDTH);
    const todayX = (chart.todayPct / 100) * timelineWidth;
    const target = todayX - visibleTimeline / 2;
    el.scrollLeft = Math.min(
      Math.max(0, target),
      Math.max(0, contentWidth - el.clientWidth),
    );
  }, [chart]);

  return (
    <div className="flex flex-col gap-2">
      <div className="text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 text-xs">
        <span className="flex items-center gap-1.5">
          <span className="border-emerald-500/60 bg-emerald-500/15 h-2.5 w-5 rounded-full border" />
          {t("subscriptions.gantt.billedPeriod")}
        </span>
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

      <div ref={scrollRef} className="overflow-x-auto rounded-lg border">
        <div className="min-w-max">
          <div className="bg-muted flex border-b">
            <div
              className="bg-muted text-muted-foreground sticky left-0 z-40 flex h-12 shrink-0 items-center border-r px-3 text-xs font-medium"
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
            const bars = barsForSubscription(
              subscription,
              billedBySubscription.get(subscription.id),
              chart.start,
              chart.end,
            );
            const visibleBars = bars
              .map((bar) => {
                const clippedStart = bar.start < chart.start ? chart.start : bar.start;
                const clippedEnd = bar.end > chart.end ? chart.end : bar.end;
                const left = chart.pct(clippedStart);
                const width = chart.pct(clippedEnd) - left;
                return { bar, clippedStart, clippedEnd, left, width };
              })
              .filter((entry) => entry.clippedEnd > entry.clippedStart && entry.width > 0);
            const rail =
              !subscription.permanent && visibleBars.length > 1
                ? {
                    left: visibleBars[0].left,
                    width:
                      visibleBars[visibleBars.length - 1].left +
                      visibleBars[visibleBars.length - 1].width -
                      visibleBars[0].left,
                  }
                : null;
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
                  className="bg-background hover:bg-muted sticky left-0 z-30 flex h-16 shrink-0 items-center gap-2 border-r px-3 text-left transition-colors"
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

                  {rail ? (
                    <div
                      className="bg-primary/10 pointer-events-none absolute top-1/2 z-[5] h-1.5 -translate-y-1/2 rounded-full"
                      style={{ left: `${rail.left}%`, width: `${rail.width}%` }}
                    />
                  ) : null}

                  {visibleBars.map(({ bar, left, width }, index) => {
                    const previous = visibleBars[index - 1];
                    const next = visibleBars[index + 1];
                    const connectedPrev =
                      !bar.permanent &&
                      !!previous &&
                      previous.bar.end.getTime() === bar.start.getTime();
                    const connectedNext =
                      !bar.permanent && !!next && bar.end.getTime() === next.bar.start.getTime();
                    const insetLeft = connectedPrev ? 0 : 1;
                    const insetRight = connectedNext ? 0 : 1;
                    // Sub-pixel rounding can leave a hairline seam between
                    // adjacent percentage-positioned segments at 100% zoom.
                    // Overlap into the next segment by 1px to hide it.
                    const overlapNext = connectedNext ? 1 : 0;
                    const kindLabel = bar.permanent
                      ? t("subscriptions.gantt.permanent")
                      : bar.billed
                        ? t("subscriptions.gantt.billedPeriod")
                        : bar.future
                          ? t("subscriptions.gantt.futurePeriod")
                          : t("subscriptions.gantt.currentPeriod");
                    const periodLabel = bar.permanent
                      ? kindLabel
                      : `${kindLabel} · ${format(bar.start, "yyyy-MM-dd")} – ${format(bar.end, "yyyy-MM-dd")}${
                          bar.billCount
                            ? ` · ${t("subscriptionDetail.paymentsSummary", {
                                count: bar.billCount,
                              })}`
                            : ""
                        }`;
                    const barClass = bar.permanent
                      ? "border-sky-500/50 bg-sky-500/15 text-sky-700 dark:text-sky-300"
                      : bar.billed
                        ? "border-emerald-500/60 bg-emerald-500/20 text-emerald-700 dark:text-emerald-300"
                        : bar.future
                          ? "border-primary/40 bg-primary/10 text-muted-foreground border-dashed"
                          : subscription.status === "paused"
                            ? "border-amber-500/50 bg-amber-500/15 text-amber-700 dark:text-amber-300"
                            : subscription.status === "cancelled" ||
                                subscription.status === "expired"
                              ? "border-muted-foreground/30 bg-muted text-muted-foreground"
                              : "border-primary/60 bg-primary/20 text-foreground";

                    return (
                      <Tooltip
                        key={`${bar.start.toISOString()}-${bar.end.toISOString()}-${index}`}
                      >
                        <TooltipTrigger asChild>
                          <button
                            type="button"
                            onClick={() => onSelect(subscription.id)}
                            aria-label={`${subscription.name} · ${periodLabel}`}
                            className={cn(
                              "absolute top-1/2 z-20 flex h-7 -translate-y-1/2 items-center overflow-hidden border px-2 text-left text-[11px] font-medium transition-[filter] hover:z-[25] hover:scale-y-125 hover:brightness-110 hover:shadow-md",
                              !connectedPrev && "rounded-l-full",
                              !connectedNext && "rounded-r-full",
                              connectedPrev && "border-l-0",
                              connectedNext && "border-r-0",
                              barClass,
                            )}
                          style={{
                            left: `calc(${left}% + ${insetLeft}px)`,
                            width: `calc(${width}% - ${insetLeft + insetRight - overlapNext}px)`,
                            minWidth: 4,
                            }}
                          >
                            <span className="truncate">
                              {bar.permanent ? t("subscriptions.gantt.permanent") : ""}
                            </span>
                          </button>
                        </TooltipTrigger>
                        <TooltipContent className="max-w-xs">
                          <div className="flex flex-col gap-0.5">
                            <span className="font-medium">{subscription.name}</span>
                            <span>{kindLabel}</span>
                            {!bar.permanent ? (
                              <span className="text-muted-foreground">
                                {format(bar.start, "yyyy-MM-dd")} –{" "}
                                {format(bar.end, "yyyy-MM-dd")}
                              </span>
                            ) : null}
                            {bar.billCount ? (
                              <span className="text-muted-foreground">
                                {t("subscriptionDetail.paymentsSummary", {
                                  count: bar.billCount,
                                })}
                              </span>
                            ) : null}
                          </div>
                        </TooltipContent>
                      </Tooltip>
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
