import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type PointerEvent,
} from "react";
import { createPortal } from "react-dom";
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
import { MinusIcon, PlusIcon } from "lucide-react";

import type { Payment, Subscription } from "@/lib/api-client";
import { fetchAllPayments } from "@/lib/payments";
import { sumDecimals } from "@/lib/currency";
import { useDictionary } from "@/hooks/use-dictionary";
import { EntityIcon } from "@/components/data-display/EntityIcon";
import { MoneyDisplay } from "@/components/data-display/money";
import { SubscriptionStatusBadge } from "@/components/data-display/StatusBadge";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/util";

const LABEL_WIDTH = 280;
const MONTH_WIDTH = 88;
const MIN_MONTH_WIDTH = 48;
const MAX_MONTH_WIDTH = 168;
const ZOOM_STEP = 16;
const MIN_MONTHS = 12;
const MAX_FUTURE_PERIODS = 12;
const BAR_HEIGHT = 28;
const BAR_GAP = 4;
const ROW_MIN_HEIGHT = 64;
const ROW_VERTICAL_PADDING = 12;

type GanttBar = {
  start: Date;
  end: Date;
  future: boolean;
  permanent: boolean;
  billed: boolean;
  current: boolean;
  billCount?: number;
  payments?: BilledPayment[];
};

type BilledPayment = {
  id: string;
  recordType: Payment["record_type"];
  billingKind: Payment["billing_kind"];
  amount: string;
  currency: string;
  paidAt: Date;
  serviceStart?: Date;
  serviceEnd?: Date;
  notes?: string;
};

type BarTooltip = {
  subscriptionName: string;
  kindLabel: string;
  permanent: boolean;
  start: Date;
  end: Date;
  billCount?: number;
  payments?: BilledPayment[];
  periodCost: string;
  currency: string;
};

type VisibleBar = {
  bar: GanttBar;
  clippedStart: Date;
  clippedEnd: Date;
  left: number;
  width: number;
};

type PlacedBar = VisibleBar & {
  lane: number;
  connectedPrev: boolean;
  connectedNext: boolean;
};

type BilledPeriod = {
  start: Date;
  end: Date;
  payments: BilledPayment[];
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
      billCount: period.payments.length,
      payments: period.payments,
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
  compact = false,
}: {
  subscriptions: Subscription[];
  onSelect?: (id: string) => void;
  compact?: boolean;
}) {
  const { t, i18n } = useTranslation();
  const { data: dictionary = [] } = useDictionary();
  const [monthWidth, setMonthWidth] = useState(MONTH_WIDTH);
  const labelWidth = compact ? 0 : LABEL_WIDTH;
  const categoryIconById = useMemo(
    () =>
      new Map(
        dictionary
          .filter((item) => item.kind === "subscription_category")
          .map((item) => [item.id, item.icon]),
      ),
    [dictionary],
  );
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
      const note = payment.notes?.trim();
      const serviceStart = localDate(payment.service_period_start);
      const serviceEnd = localDate(payment.service_period_end);
      const entry: BilledPayment = {
        id: payment.id,
        recordType: payment.record_type,
        billingKind: payment.billing_kind,
        amount: payment.amount,
        currency: payment.currency,
        paidAt: new Date(payment.paid_at),
        serviceStart: serviceStart ?? undefined,
        serviceEnd: serviceEnd ?? undefined,
        notes: note || undefined,
      };
      const existing = periods.get(key);
      if (existing) {
        existing.payments.push(entry);
      } else {
        periods.set(key, {
          start,
          end,
          payments: [entry],
        });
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
  const timelineWidth = chart.months.length * monthWidth;
  const todayInRange = chart.today >= chart.start && chart.today < chart.end;
  const scrollRef = useRef<HTMLDivElement>(null);
  const pendingCenterRef = useRef<number | null>(null);
  const [barTooltip, setBarTooltip] = useState<BarTooltip | null>(null);
  const tooltipRef = useRef<HTMLDivElement>(null);
  const pointerRef = useRef({ x: 0, y: 0 });

  const positionTooltip = useCallback(() => {
    const element = tooltipRef.current;
    if (!element) return;
    const rect = element.getBoundingClientRect();
    const margin = 8;
    const gap = 12;
    const { x, y } = pointerRef.current;
    let left = x + gap;
    let top = y + gap;
    if (left + rect.width > window.innerWidth - margin) {
      left = x - rect.width - gap;
    }
    if (top + rect.height > window.innerHeight - margin) {
      top = y - rect.height - gap;
    }
    left = Math.min(Math.max(margin, left), Math.max(margin, window.innerWidth - rect.width - margin));
    top = Math.min(Math.max(margin, top), Math.max(margin, window.innerHeight - rect.height - margin));
    element.style.left = `${left}px`;
    element.style.top = `${top}px`;
    element.style.visibility = "visible";
  }, []);

  useLayoutEffect(() => {
    if (barTooltip) positionTooltip();
  }, [barTooltip, positionTooltip]);

  const showBarTooltip = (event: PointerEvent<HTMLButtonElement>, data: BarTooltip) => {
    if (event.pointerType === "touch") return;
    pointerRef.current = { x: event.clientX, y: event.clientY };
    setBarTooltip(data);
  };

  // Historical bills can push the range years back; keep today centered on
  // first render and whenever the range changes. Zooming preserves the
  // viewport's center date instead of snapping back to today.
  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const timelineWidth = chart.months.length * monthWidth;
    const contentWidth = labelWidth + timelineWidth;
    const visibleTimeline = Math.max(0, el.clientWidth - labelWidth);
    const pendingCenter = pendingCenterRef.current;
    let target: number;
    if (pendingCenter !== null) {
      pendingCenterRef.current = null;
      target = pendingCenter * timelineWidth - visibleTimeline / 2;
    } else {
      const todayX = (chart.todayPct / 100) * timelineWidth;
      target = todayX - visibleTimeline / 2;
    }
    el.scrollLeft = Math.min(
      Math.max(0, target),
      Math.max(0, contentWidth - el.clientWidth),
    );
  }, [chart, labelWidth, monthWidth]);

  const zoomTo = (nextWidth: number) => {
    const clamped = Math.min(MAX_MONTH_WIDTH, Math.max(MIN_MONTH_WIDTH, nextWidth));
    if (clamped === monthWidth) return;
    const el = scrollRef.current;
    if (el) {
      const visibleTimeline = Math.max(0, el.clientWidth - labelWidth);
      const currentTimelineWidth = chart.months.length * monthWidth;
      if (currentTimelineWidth > 0) {
        pendingCenterRef.current = Math.min(
          1,
          Math.max(0, (el.scrollLeft + visibleTimeline / 2) / currentTimelineWidth),
        );
      }
    }
    setMonthWidth(clamped);
  };
  const zoomPercent = Math.round((monthWidth / MONTH_WIDTH) * 100);

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-start justify-between gap-3">
        <div className="text-muted-foreground flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1 text-xs">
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
        <div
          role="group"
          aria-label={t("subscriptions.gantt.zoom")}
          className="flex shrink-0 items-center gap-1.5"
        >
          <Button
            type="button"
            variant="outline"
            size="icon-sm"
            disabled={monthWidth <= MIN_MONTH_WIDTH}
            aria-label={t("subscriptions.gantt.zoomOut")}
            onClick={() => zoomTo(monthWidth - ZOOM_STEP)}
          >
            <MinusIcon className="size-4" aria-hidden />
          </Button>
          <span className="text-muted-foreground w-9 text-center text-[11px] tabular-nums">
            {zoomPercent}%
          </span>
          <Button
            type="button"
            variant="outline"
            size="icon-sm"
            disabled={monthWidth >= MAX_MONTH_WIDTH}
            aria-label={t("subscriptions.gantt.zoomIn")}
            onClick={() => zoomTo(monthWidth + ZOOM_STEP)}
          >
            <PlusIcon className="size-4" aria-hidden />
          </Button>
        </div>
      </div>

      <div
        ref={scrollRef}
        className="overflow-x-auto rounded-lg border"
        onScroll={() => setBarTooltip(null)}
      >
        <div className="min-w-max">
          <div className="bg-muted flex border-b">
            {!compact ? (
              <div
                className="bg-muted text-muted-foreground sticky left-0 z-40 flex h-12 shrink-0 items-center border-r px-3 text-xs font-medium"
                style={{ width: LABEL_WIDTH }}
              >
                {t("subscriptions.gantt.service")}
              </div>
            ) : null}
            <div className="relative flex h-12" style={{ width: timelineWidth }}>
              {chart.months.map((month) => (
                <div
                  key={month.toISOString()}
                  className="flex shrink-0 flex-col items-center justify-center border-r last:border-r-0"
                  style={{ width: monthWidth }}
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
            const visibleBars: VisibleBar[] = bars
              .map((bar) => {
                const clippedStart = bar.start < chart.start ? chart.start : bar.start;
                const clippedEnd = bar.end > chart.end ? chart.end : bar.end;
                const left = chart.pct(clippedStart);
                const width = chart.pct(clippedEnd) - left;
                return { bar, clippedStart, clippedEnd, left, width };
              })
              .filter((entry) => entry.clippedEnd > entry.clippedStart && entry.width > 0);
            const orderedVisibleBars = [...visibleBars].sort(
              (a, b) =>
                a.bar.start.getTime() - b.bar.start.getTime() ||
                b.bar.end.getTime() - a.bar.end.getTime(),
            );
            const laneEnds: number[] = [];
            const placedBars: PlacedBar[] = [];
            for (const entry of orderedVisibleBars) {
              let lane = laneEnds.findIndex((end) => end <= entry.bar.start.getTime());
              if (lane === -1) {
                lane = laneEnds.length;
                laneEnds.push(0);
              }
              laneEnds[lane] = entry.bar.end.getTime();
              placedBars.push({
                ...entry,
                lane,
                connectedPrev: false,
                connectedNext: false,
              });
            }
            const laneCount = laneEnds.length;
            const laneGroups: PlacedBar[][] = Array.from({ length: laneCount }, () => []);
            for (const entry of placedBars) {
              laneGroups[entry.lane].push(entry);
            }
            for (const group of laneGroups) {
              group.sort(
                (a, b) =>
                  a.bar.start.getTime() - b.bar.start.getTime() ||
                  a.bar.end.getTime() - b.bar.end.getTime(),
              );
              group.forEach((entry, index) => {
                const previous = group[index - 1];
                const next = group[index + 1];
                entry.connectedPrev =
                  !entry.bar.permanent &&
                  !!previous &&
                  previous.bar.end.getTime() === entry.bar.start.getTime();
                entry.connectedNext =
                  !entry.bar.permanent &&
                  !!next &&
                  entry.bar.end.getTime() === next.bar.start.getTime();
              });
            }
            const rowHeight =
              laneCount <= 1
                ? ROW_MIN_HEIGHT
                : laneCount * BAR_HEIGHT + (laneCount - 1) * BAR_GAP + ROW_VERTICAL_PADDING;
            const lanesHeight = laneCount * BAR_HEIGHT + Math.max(0, laneCount - 1) * BAR_GAP;
            const lanesTop = (rowHeight - lanesHeight) / 2;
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
                {!compact ? (
                  <button
                    type="button"
                    onClick={() => onSelect?.(subscription.id)}
                  className="bg-background hover:bg-muted sticky left-0 z-30 flex shrink-0 items-center gap-2 border-r px-3 text-left transition-colors"
                  style={{ width: LABEL_WIDTH, height: rowHeight }}
                >
                  <EntityIcon
                    src={subscription.logo_url}
                    categoryIcon={categoryIconById.get(subscription.category_id ?? "")}
                    className="size-7 shrink-0"
                  />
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
                ) : null}

                <div
                  className="relative shrink-0"
                  style={{ width: timelineWidth, height: rowHeight }}
                >
                  <div className="pointer-events-none absolute inset-0 flex">
                    {chart.months.map((month) => (
                      <div
                        key={month.toISOString()}
                        className="border-border/60 shrink-0 border-r last:border-r-0"
                        style={{ width: monthWidth }}
                      />
                    ))}
                  </div>
                  {todayInRange ? (
                    <div
                      className="bg-primary/40 pointer-events-none absolute inset-y-0 z-10 w-px"
                      style={{ left: `${chart.todayPct}%` }}
                    />
                  ) : null}

                  {laneGroups.map((group, lane) => {
                    if (subscription.permanent || group.length < 2) return null;
                    const first = group[0];
                    const last = group[group.length - 1];
                    return (
                      <div
                        key={`rail-${lane}`}
                        className="bg-primary/10 pointer-events-none absolute z-[5] h-1.5 -translate-y-1/2 rounded-full"
                        style={{
                          left: `${first.left}%`,
                          width: `${last.left + last.width - first.left}%`,
                          top: lanesTop + lane * (BAR_HEIGHT + BAR_GAP) + BAR_HEIGHT / 2,
                        }}
                      />
                    );
                  })}

                  {placedBars.map(
                    ({ bar, left, width, lane, connectedPrev, connectedNext }, index) => {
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

                    const tooltipData: BarTooltip = {
                      subscriptionName: subscription.name,
                      kindLabel,
                      permanent: bar.permanent,
                      start: bar.start,
                      end: bar.end,
                      billCount: bar.billCount,
                      payments: bar.payments,
                      periodCost: subscription.amount,
                      currency: subscription.currency,
                    };

                    return (
                      <button
                        key={`${bar.start.toISOString()}-${bar.end.toISOString()}-${index}`}
                        type="button"
                        onClick={() => onSelect?.(subscription.id)}
                        aria-label={`${subscription.name} · ${periodLabel}`}
                        onPointerEnter={(event) => showBarTooltip(event, tooltipData)}
                        onPointerMove={(event) => {
                          if (event.pointerType === "touch") return;
                          pointerRef.current = { x: event.clientX, y: event.clientY };
                          positionTooltip();
                        }}
                        onPointerLeave={() => setBarTooltip(null)}
                        onFocus={(event) => {
                          if (!event.currentTarget.matches(":focus-visible")) return;
                          const rect = event.currentTarget.getBoundingClientRect();
                          const visibleLeft = Math.max(rect.left, 0);
                          const visibleRight = Math.min(rect.right, window.innerWidth);
                          pointerRef.current = {
                            x:
                              visibleRight > visibleLeft
                                ? (visibleLeft + visibleRight) / 2
                                : Math.min(Math.max(rect.left, 8), window.innerWidth - 8),
                            y: Math.max(rect.top, 8),
                          };
                          setBarTooltip(tooltipData);
                        }}
                        onBlur={() => setBarTooltip(null)}
                        className={cn(
                          "absolute z-20 flex h-7 items-center overflow-hidden border px-2 text-left text-[11px] font-medium transition-[filter] hover:z-[25] hover:scale-y-125 hover:brightness-110 hover:shadow-md",
                          !connectedPrev && "rounded-l-full",
                          !connectedNext && "rounded-r-full",
                          connectedPrev && "border-l-0",
                          connectedNext && "border-r-0",
                          barClass,
                        )}
                        style={{
                          top: lanesTop + lane * (BAR_HEIGHT + BAR_GAP),
                          left: `calc(${left}% + ${insetLeft}px)`,
                          width: `calc(${width}% - ${insetLeft + insetRight - overlapNext}px)`,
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
      {barTooltip
        ? createPortal(
            <div
              ref={tooltipRef}
              role="tooltip"
              style={{ left: 0, top: 0, visibility: "hidden" }}
              className="bg-popover text-popover-foreground pointer-events-none fixed z-[100] max-w-xs overflow-hidden rounded-md border px-2 py-1 text-xs shadow-md"
            >
              <div className="flex flex-col gap-0.5">
                <span className="font-medium">{barTooltip.subscriptionName}</span>
                <span>{barTooltip.kindLabel}</span>
                {!barTooltip.permanent ? (
                  <span className="text-muted-foreground">
                    {format(barTooltip.start, "yyyy-MM-dd")} –{" "}
                    {format(barTooltip.end, "yyyy-MM-dd")}
                  </span>
                ) : null}
                {barTooltip.billCount ? (
                  <span className="text-muted-foreground">
                    {t("subscriptionDetail.paymentsSummary", {
                      count: barTooltip.billCount,
                    })}
                  </span>
                ) : null}
                {!barTooltip.permanent ? (
                  <span className="flex items-center justify-between gap-3">
                    <span className="text-muted-foreground">
                      {t("subscriptions.gantt.periodCost")}
                    </span>
                    <MoneyDisplay
                      amount={barTooltip.periodCost}
                      currency={barTooltip.currency}
                    />
                  </span>
                ) : null}
                {barTooltip.payments && barTooltip.payments.length > 0 ? (
                  <>
                    <span className="flex items-center justify-between gap-3 border-t pt-1">
                      <span className="text-muted-foreground">
                        {t("subscriptions.gantt.actualSpend")}
                      </span>
                      <MoneyDisplay
                        amount={sumDecimals(
                          barTooltip.payments.map((payment) =>
                            payment.recordType === "refund"
                              ? `-${payment.amount}`
                              : payment.amount,
                          ),
                        )}
                        currency={barTooltip.currency}
                      />
                    </span>
                    <span className="flex flex-col gap-1 border-t pt-1">
                      <span className="text-muted-foreground">
                        {t("subscriptions.gantt.billDetails")}
                      </span>
                      {barTooltip.payments.map((payment) => (
                        <span key={payment.id} className="flex flex-col gap-0.5">
                          <span className="flex items-center justify-between gap-3">
                            <span>
                              {payment.recordType === "refund"
                                ? t("payments.refund")
                                : payment.billingKind === "adjustment"
                                  ? t("payments.billingKinds.adjustment")
                                  : t("payments.charge")}
                              <span className="text-muted-foreground">
                                {" · "}
                                {format(payment.paidAt, "yyyy-MM-dd")}
                              </span>
                            </span>
                            <MoneyDisplay
                              amount={
                                payment.recordType === "refund"
                                  ? `-${payment.amount}`
                                  : payment.amount
                              }
                              currency={payment.currency}
                            />
                          </span>
                          {payment.billingKind === "adjustment" &&
                          payment.serviceStart &&
                          payment.serviceEnd ? (
                            <span className="text-muted-foreground">
                              {t("payments.servicePeriod")}:{" "}
                              {format(payment.serviceStart, "yyyy-MM-dd")} –{" "}
                              {format(payment.serviceEnd, "yyyy-MM-dd")}
                            </span>
                          ) : null}
                          {payment.notes ? (
                            <span className="text-muted-foreground whitespace-pre-wrap">
                              {t("payments.notes")}: {payment.notes}
                            </span>
                          ) : null}
                        </span>
                      ))}
                    </span>
                  </>
                ) : null}
              </div>
            </div>,
            document.body,
          )
        : null}
    </div>
  );
}
