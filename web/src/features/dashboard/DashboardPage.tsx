import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import {
  ActivityIcon,
  AlertTriangleIcon,
  ArrowRightIcon,
  BoxesIcon,
  CalendarRangeIcon,
  CoinsIcon,
  CreditCardIcon,
  PackageIcon,
  TrendingUpIcon,
  WalletIcon,
} from "lucide-react";

import { api } from "@/lib/api-client";
import { minorUnits } from "@/lib/currency";
import { getNextRenewalDate } from "@/lib/subscription-dates";
import { useDictionary } from "@/hooks/use-dictionary";
import { EmptyState } from "@/components/feedback/EmptyState";
import { MoneyDisplay, DateFormat } from "@/components/data-display/money";
import { CategoryIcon } from "@/components/data-display/CategoryIcon";
import { TrendAreaChart } from "@/components/data-display/TrendAreaChart";
import { ForecastChart } from "@/components/data-display/ForecastChart";
import { DonutChart, type DonutDatum } from "@/components/data-display/DonutChart";
import { BarList, type BarListItem } from "@/components/data-display/BarList";
import { ColumnChart } from "@/components/data-display/ColumnChart";
import { RadialProgress } from "@/components/data-display/RadialProgress";
import { PageHeader } from "@/components/layout/PageHeader";
import { StatCard } from "@/components/data-display/StatCard";
import { AutoRenewBadge, ManualRenewBadge } from "@/components/data-display/StatusBadge";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";

type Overview = {
  actual: {
    total_spent: string;
    by_month: { month: string; total: string }[];
    by_category: {
      id?: string;
      name: string;
      parent_id?: string | null;
      parent_name?: string | null;
      total: string;
    }[];
    by_currency: Record<string, string>;
    base_currency: string;
  };
  forecast: {
    monthly_cost_by_currency: Record<string, string>;
    yearly_cost_by_currency: Record<string, string>;
    by_month: { month: string; by_currency: Record<string, string> }[];
  };
  live_subscriptions: number;
  expiring_soon: number;
};

type LegendEntry = {
  key: string;
  name: string;
  color: string;
  amount: string;
  description?: ReactNode;
  icon?: ReactNode;
  href?: string;
};

const CHART_COLORS = [
  "var(--color-chart-1)",
  "var(--color-chart-2)",
  "var(--color-chart-3)",
  "var(--color-chart-4)",
  "var(--color-chart-5)",
];

const STATUS_ORDER = ["in_use", "idle", "retired", "sold", "lost"] as const;

const STATUS_COLORS: Record<string, string> = {
  in_use: "var(--color-chart-2)",
  idle: "var(--color-chart-4)",
  retired: "var(--color-chart-3)",
  sold: "var(--color-chart-5)",
  lost: "var(--color-chart-1)",
};

const AGE_BUCKETS = [
  { key: "lt6m", maxDays: 180 },
  { key: "lt1y", maxDays: 365 },
  { key: "lt2y", maxDays: 730 },
  { key: "lt3y", maxDays: 1095 },
  { key: "gt3y", maxDays: Number.POSITIVE_INFINITY },
] as const;

const MONTHS_BACK = 11;
const FORECAST_MONTHS = 12;

function recentMonthKeys(startOffset: number, count: number): string[] {
  const now = new Date();
  return Array.from({ length: count }, (_, index) => {
    const date = new Date(
      Date.UTC(now.getUTCFullYear(), now.getUTCMonth() + startOffset + index, 1),
    );
    return `${date.getUTCFullYear()}-${String(date.getUTCMonth() + 1).padStart(2, "0")}`;
  });
}

function SectionHeading({
  icon,
  title,
  hint,
}: {
  icon: ReactNode;
  title: string;
  hint: string;
}) {
  return (
    <div className="flex items-center gap-3">
      <span className="bg-muted text-muted-foreground flex size-9 items-center justify-center rounded-lg [&_svg]:size-4">
        {icon}
      </span>
      <div>
        <h2 className="text-base font-semibold tracking-tight">{title}</h2>
        <p className="text-muted-foreground text-xs">{hint}</p>
      </div>
    </div>
  );
}

function ChartCard({
  title,
  description,
  action,
  className,
  contentClassName,
  children,
}: {
  title: ReactNode;
  description?: ReactNode;
  action?: ReactNode;
  className?: string;
  contentClassName?: string;
  children: ReactNode;
}) {
  return (
    <Card className={className}>
      <CardHeader>
        <div className="flex items-start justify-between gap-3">
          <div className="flex min-w-0 flex-col gap-1.5">
            <CardTitle>{title}</CardTitle>
            {description ? <CardDescription>{description}</CardDescription> : null}
          </div>
          {action}
        </div>
      </CardHeader>
      <CardContent className={contentClassName}>{children}</CardContent>
    </Card>
  );
}

function MultiCurrencyAmount({ entries }: { entries: [string, string][] }) {
  if (entries.length === 0) return <>—</>;
  return (
    <div className="flex flex-col">
      {entries.map(([cur, amt]) => (
        <span key={cur} className="tabular-nums leading-tight">
          <MoneyDisplay amount={amt} currency={cur} />
        </span>
      ))}
    </div>
  );
}

// ---------- page ----------

export function DashboardPage() {
  const { t, i18n } = useTranslation();
  const { data: dictionary = [] } = useDictionary();
  const categories = dictionary.filter((item) => item.kind === "subscription_category");
  const iconById = new Map(categories.map((category) => [category.id, category.icon]));
  const equipmentCategories = dictionary.filter((item) => item.kind === "equipment_category");
  const equipmentCategoryById = new Map(
    equipmentCategories.map((category) => [category.id, category]),
  );

  const overview = useQuery({
    queryKey: ["analytics", "overview"],
    queryFn: async () => {
      const { data, error } = await api.GET("/analytics/overview");
      if (error) throw error;
      return data as Overview;
    },
  });
  const data = overview.data;
  const isLoading = overview.isLoading;

  // Equipment lives on the overview too: read every page so the storage
  // charts describe the whole collection, not just the first page.
  const equipment = useQuery({
    queryKey: ["equipment", "overview"],
    queryFn: async () => {
      const fetchPage = async (page: number) => {
        const { data, error } = await api.GET("/equipment", {
          params: { query: { sort: "daily_desc", page, page_size: 100 } },
        });
        if (error) throw error;
        return data;
      };
      const first = await fetchPage(1);
      const firstItems = first.equipment ?? [];
      const total = first.total ?? firstItems.length;
      let items = firstItems;
      let page = 2;
      while (items.length < total && page <= 20) {
        const next = await fetchPage(page);
        const nextItems = next.equipment ?? [];
        items = items.concat(nextItems);
        if (nextItems.length === 0) break;
        page += 1;
      }
      return { items, summary: first.summary, total };
    },
  });
  const equipmentItems = equipment.data?.items ?? [];
  const equipmentSummary = equipment.data?.summary;
  const equipmentLoading = equipment.isLoading;

  const upcoming = useQuery({
    queryKey: ["subscriptions", "upcoming"],
    queryFn: async () => {
      const { data, error } = await api.GET("/subscriptions", {
        params: { query: { sort_by: "next_renewal_date", page_size: 5 } },
      });
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });

  const upcomingItems = (upcoming.data?.subscriptions ?? [])
    .map((subscription) => ({
      sub: subscription,
      at: getNextRenewalDate(subscription),
    }))
    .filter((entry): entry is { sub: (typeof entry)["sub"]; at: string } => !!entry.at)
    .sort((a, b) => Date.parse(a.at) - Date.parse(b.at))
    .slice(0, 5);

  // ---------- economic data ----------

  const baseCurrency = data?.actual.base_currency ?? "";
  const monthTick = (month: string) => {
    const [year, monthNumber] = month.split("-").map(Number);
    if (!year || !monthNumber) return month;
    return new Intl.DateTimeFormat(i18n.language, { month: "short" }).format(
      new Date(Date.UTC(year, monthNumber - 1, 1)),
    );
  };

  const actualByMonth = new Map(
    (data?.actual.by_month ?? []).map((point) => [point.month, point.total]),
  );
  const hasActual = (data?.actual.by_month.length ?? 0) > 0;
  const actualTrend = hasActual
    ? recentMonthKeys(-MONTHS_BACK, MONTHS_BACK + 1).map((month) => {
        const amount = actualByMonth.get(month) ?? "0";
        return { label: month, value: Number(amount), display: `${baseCurrency} ${amount}` };
      })
    : [];

  const forecastByMonth = new Map(
    (data?.forecast.by_month ?? []).map((point) => [point.month, point.by_currency]),
  );
  const forecastData = recentMonthKeys(0, FORECAST_MONTHS).map((month) => {
    const raw = forecastByMonth.get(month) ?? {};
    return {
      month,
      byCurrency: Object.fromEntries(
        Object.entries(raw).map(([currency, amount]) => [currency, Number(amount)]),
      ),
      raw,
    };
  });
  const forecastTotals = new Map<string, number>();
  for (const point of forecastData) {
    for (const [currency, value] of Object.entries(point.byCurrency)) {
      forecastTotals.set(currency, (forecastTotals.get(currency) ?? 0) + value);
    }
  }
  const forecastCurrencies = [...forecastTotals.entries()]
    .filter(([, total]) => total > 0)
    .sort((a, b) => b[1] - a[1])
    .map(([code], index) => ({
      code,
      color: CHART_COLORS[index % CHART_COLORS.length],
    }));

  const categoryLabel = (row: { id?: string; name: string; parent_name?: string | null }) =>
    row.id
      ? row.parent_name
        ? `${row.parent_name} · ${row.name}`
        : row.name
      : t("dashboard.uncategorized");

  const positiveCategories = [...(data?.actual.by_category ?? [])]
    .filter((row) => Number(row.total) > 0)
    .sort((a, b) => Number(b.total) - Number(a.total));
  const topCategories = positiveCategories.slice(0, 5);
  const otherCategories = positiveCategories.slice(5);
  const otherCategoryTotal = otherCategories.reduce(
    (sum, row) => sum + Number(row.total),
    0,
  );

  const categoryCenter = (
    <span className="flex flex-col items-center">
      <span className="text-muted-foreground text-[11px]">{t("dashboard.totalSpent")}</span>
      <MoneyDisplay
        amount={data?.actual.total_spent ?? "0"}
        currency={baseCurrency}
        className="text-sm font-semibold"
      />
    </span>
  );

  const categorySlices: DonutDatum[] = topCategories.map((row, index) => ({
    key: row.id ?? "uncategorized",
    name: categoryLabel(row),
    value: Number(row.total),
    display: `${baseCurrency} ${row.total}`,
    color: CHART_COLORS[index % CHART_COLORS.length],
  }));
  if (otherCategoryTotal > 0) {
    const amount = otherCategoryTotal.toFixed(minorUnits(baseCurrency));
    categorySlices.push({
      key: "other",
      name: t("dashboard.other"),
      value: otherCategoryTotal,
      display: `${baseCurrency} ${amount}`,
      color: "var(--muted-foreground)",
    });
  }

  const categoryLegend: LegendEntry[] = topCategories.map((row, index) => ({
    key: row.id ?? "uncategorized",
    name: categoryLabel(row),
    color: CHART_COLORS[index % CHART_COLORS.length],
    amount: row.total,
    icon: row.id ? <CategoryIcon name={iconById.get(row.id)} className="size-3.5" /> : undefined,
    href: row.id ? `/subscriptions?category=${row.id}` : undefined,
  }));
  if (otherCategoryTotal > 0) {
    const names = otherCategories
      .map(
        (row) =>
          `${categoryLabel(row)} (${baseCurrency} ${row.total})`,
      )
      .join(" · ");
    categoryLegend.push({
      key: "other",
      name: t("dashboard.other"),
      color: "var(--muted-foreground)",
      amount: otherCategoryTotal.toFixed(minorUnits(baseCurrency)),
      description: t("dashboard.otherIncludes", { names }),
    });
  }

  const currencyItems: BarListItem[] = Object.entries(data?.actual.by_currency ?? {})
    .filter(([, amount]) => Number(amount) > 0)
    .sort((a, b) => Number(b[1]) - Number(a[1]))
    .map(([currency, amount], index) => ({
      key: currency,
      name: currency,
      value: Number(amount),
      display: `${currency} ${amount}`,
      color: CHART_COLORS[index % CHART_COLORS.length],
    }));

  // ---------- storage data ----------

  const statusCounts = new Map<string, number>();
  for (const item of equipmentItems) {
    statusCounts.set(item.status, (statusCounts.get(item.status) ?? 0) + 1);
  }
  const statusSlices: DonutDatum[] = STATUS_ORDER.map((status) => ({
    key: status,
    name: t(`equipment.status.${status}`),
    value: statusCounts.get(status) ?? 0,
    display: t("dashboard.itemCount", { count: statusCounts.get(status) ?? 0 }),
    color: STATUS_COLORS[status] ?? CHART_COLORS[0],
  })).filter((slice) => slice.value > 0);

  const equipmentCategoryGroups = new Map<
    string,
    { key: string; name: string; count: number; icon?: string; href?: string }
  >();
  for (const item of equipmentItems) {
    const key = item.category_id ?? "__none__";
    const existing = equipmentCategoryGroups.get(key);
    if (existing) {
      existing.count += 1;
      continue;
    }
    const category = item.category_id ? equipmentCategoryById.get(item.category_id) : undefined;
    const parent = category?.parent_id
      ? equipmentCategoryById.get(category.parent_id)
      : undefined;
    const name = category
      ? parent
        ? `${parent.name} · ${category.name}`
        : category.name
      : item.category_name || t("equipment.noCategory");
    equipmentCategoryGroups.set(key, {
      key,
      name,
      count: 1,
      icon: category?.icon,
      href: item.category_id ? `/equipment?category=${item.category_id}` : undefined,
    });
  }
  const sortedEquipmentCategories = [...equipmentCategoryGroups.values()].sort(
    (a, b) => b.count - a.count,
  );
  const equipmentCategoryItems: BarListItem[] = sortedEquipmentCategories
    .slice(0, 8)
    .map((group) => ({
      key: group.key,
      name: group.name,
      value: group.count,
      display: t("dashboard.itemCount", { count: group.count }),
      icon: <CategoryIcon name={group.icon} className="text-muted-foreground size-3.5" />,
      href: group.href,
    }));
  const otherEquipmentGroups = sortedEquipmentCategories.slice(8);
  const otherEquipmentCount = otherEquipmentGroups.reduce((sum, group) => sum + group.count, 0);
  if (otherEquipmentCount > 0) {
    const names = otherEquipmentGroups
      .map((group) => `${group.name} (${t("dashboard.itemCount", { count: group.count })})`)
      .join(" · ");
    equipmentCategoryItems.push({
      key: "__other__",
      name: t("dashboard.other"),
      value: otherEquipmentCount,
      display: t("dashboard.itemCount", { count: otherEquipmentCount }),
      description: t("dashboard.otherIncludes", { names }),
    });
  }

  const ageCounts = new Map<string, number>();
  for (const item of equipmentItems) {
    const bucket =
      AGE_BUCKETS.find((candidate) => item.days_held <= candidate.maxDays) ??
      AGE_BUCKETS[AGE_BUCKETS.length - 1];
    ageCounts.set(bucket.key, (ageCounts.get(bucket.key) ?? 0) + 1);
  }
  const ageData = AGE_BUCKETS.map((bucket) => {
    const count = ageCounts.get(bucket.key) ?? 0;
    return {
      label: t(`dashboard.ageBuckets.${bucket.key}`),
      value: count,
      display: t("dashboard.itemCount", { count }),
    };
  });

  const activeEquipment = equipmentItems.filter(
    (item) => item.status === "in_use" || item.status === "idle",
  );
  const lifespanItems = activeEquipment.filter((item) => (item.expected_lifespan_months ?? 0) > 0);
  const lifespanRatio =
    lifespanItems.length === 0
      ? 0
      : lifespanItems.reduce((sum, item) => {
          const lifespanDays = (item.expected_lifespan_months ?? 1) * 30.4375;
          return sum + Math.min(1, item.days_held / lifespanDays);
        }, 0) / lifespanItems.length;

  const topEquipment = equipmentItems.slice(0, 3);
  const hasEquipment = equipmentItems.length > 0;
  const equipmentTotal = equipmentSummary?.total ?? equipmentItems.length;

  return (
    <div className="flex flex-col gap-6">
      <PageHeader title={t("dashboard.title")} description={t("dashboard.subtitle")} />

      {/* ---------- economics ---------- */}
      <section className="flex flex-col gap-4">
        <SectionHeading
          icon={<CoinsIcon />}
          title={t("dashboard.economyTitle")}
          hint={t("dashboard.economyHint")}
        />

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
          <StatCard
            loading={isLoading}
            icon={<WalletIcon />}
            label={t("dashboard.totalSpent")}
            value={
              data ? (
                <MoneyDisplay
                  amount={data.actual.total_spent}
                  currency={data.actual.base_currency}
                />
              ) : null
            }
            hint={
              data ? t("dashboard.totalSpentHint", { currency: data.actual.base_currency }) : undefined
            }
          />
          <StatCard
            loading={isLoading}
            icon={<TrendingUpIcon />}
            label={t("dashboard.monthlyCost")}
            value={
              data ? (
                <MultiCurrencyAmount
                  entries={Object.entries(data.forecast.monthly_cost_by_currency ?? {})}
                />
              ) : null
            }
            hint={t("dashboard.monthlyCostHint")}
          />
          <StatCard
            loading={isLoading}
            icon={<CreditCardIcon />}
            label={t("dashboard.liveSubscriptions")}
            value={data?.live_subscriptions ?? 0}
          />
          <StatCard
            loading={isLoading}
            icon={<AlertTriangleIcon />}
            label={t("dashboard.expiringSoon")}
            value={data?.expiring_soon ?? 0}
            hint={t("dashboard.expiringSoonHint")}
          />
        </div>

        <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
          <ChartCard
            className="lg:col-span-8"
            title={t("dashboard.actualByMonth")}
            action={
              <Badge variant="muted">
                <CalendarRangeIcon aria-hidden />
                {t("dashboard.last12Months")}
              </Badge>
            }
            description={
              data
                ? t("dashboard.actualHint", { currency: data.actual.base_currency })
                : undefined
            }
          >
            {isLoading ? (
              <Skeleton className="h-56 w-full" />
            ) : (
              <TrendAreaChart data={actualTrend} tickFormatter={monthTick} />
            )}
          </ChartCard>

          <ChartCard
            className="lg:col-span-4"
            title={t("dashboard.currencyTitle")}
            description={t("dashboard.currencyHint")}
          >
            {isLoading ? (
              <Skeleton className="h-40 w-full" />
            ) : (
              <BarList items={currencyItems} />
            )}
          </ChartCard>

          <ChartCard
            className="lg:col-span-8"
            title={t("dashboard.forecastByMonth")}
            action={
              <Badge variant="muted">
                <CalendarRangeIcon aria-hidden />
                {t("dashboard.next12Months")}
              </Badge>
            }
            description={t("dashboard.forecastHint")}
          >
            {isLoading ? (
              <Skeleton className="h-56 w-full" />
            ) : (
              <ForecastChart
                data={forecastData}
                currencies={forecastCurrencies}
                tickFormatter={monthTick}
              />
            )}
          </ChartCard>

          <ChartCard
            className="lg:col-span-4"
            title={t("dashboard.upcoming")}
            contentClassName="px-0"
          >
            {upcoming.isLoading ? (
              <div className="flex flex-col gap-2 px-6">
                {[0, 1, 2].map((index) => (
                  <Skeleton key={index} className="h-9 w-full" />
                ))}
              </div>
            ) : upcomingItems.length === 0 ? (
              <EmptyState
                icon={<CreditCardIcon />}
                title={t("dashboard.upcomingEmpty")}
                className="py-10"
              />
            ) : (
              <div className="flex flex-col">
                {upcomingItems.map(({ sub, at }) => (
                  <Link
                    key={sub.id}
                    to={`/subscriptions?view=${sub.id}`}
                    className="hover:bg-accent flex flex-col gap-1 border-b px-6 py-2.5 text-sm last:border-0"
                  >
                    <span className="flex items-center justify-between gap-2">
                      <span className="truncate font-medium">{sub.name}</span>
                      <MoneyDisplay
                        amount={sub.amount}
                        currency={sub.currency}
                        className="shrink-0 tabular-nums"
                      />
                    </span>
                    <span className="text-muted-foreground flex flex-wrap items-center gap-2 text-xs">
                      <DateFormat date={at} />
                      {sub.auto_renew ? <AutoRenewBadge /> : <ManualRenewBadge />}
                      <ArrowRightIcon className="ml-auto size-3.5" aria-hidden />
                    </span>
                  </Link>
                ))}
              </div>
            )}
          </ChartCard>

          <ChartCard className="lg:col-span-12" title={t("dashboard.byCategory")}>
            {isLoading ? (
              <Skeleton className="h-56 w-full" />
            ) : categoryLegend.length === 0 ? (
              <div className="text-muted-foreground flex h-56 items-center justify-center text-sm">
                —
              </div>
            ) : (
              <div className="grid gap-6 sm:grid-cols-[220px_1fr] sm:items-center">
                <DonutChart data={categorySlices} center={categoryCenter} height={220} />
                <div className="flex flex-col gap-2">
                  {categoryLegend.map((entry) => (
                    <div key={entry.key} className="flex flex-col gap-1">
                      <div className="flex items-center justify-between gap-3">
                      {entry.href ? (
                        <Link
                          to={entry.href}
                          className="hover:text-foreground flex min-w-0 flex-1 items-center gap-2"
                        >
                          <span
                            className="size-2.5 shrink-0 rounded-full"
                            style={{ backgroundColor: entry.color }}
                            aria-hidden
                          />
                          {entry.icon ? (
                            <span className="text-muted-foreground flex size-4 shrink-0 items-center justify-center">
                              {entry.icon}
                            </span>
                          ) : null}
                          <span className="truncate text-sm">{entry.name}</span>
                        </Link>
                      ) : (
                        <span className="flex min-w-0 flex-1 items-center gap-2">
                          <span
                            className="size-2.5 shrink-0 rounded-full"
                            style={{ backgroundColor: entry.color }}
                            aria-hidden
                          />
                          <span className="truncate text-sm">{entry.name}</span>
                        </span>
                      )}
                      <MoneyDisplay
                        amount={entry.amount}
                        currency={baseCurrency}
                        className="text-muted-foreground shrink-0 text-sm tabular-nums"
                      />
                      </div>
                      {entry.description ? (
                        <div className="text-muted-foreground text-xs leading-snug">
                          {entry.description}
                        </div>
                      ) : null}
                    </div>
                  ))}
                </div>
              </div>
            )}
          </ChartCard>
        </div>
      </section>

      {/* ---------- storage ---------- */}
      <section className="flex flex-col gap-4">
        <SectionHeading
          icon={<PackageIcon />}
          title={t("dashboard.storageTitle")}
          hint={t("dashboard.storageHint")}
        />

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
          <StatCard
            loading={equipmentLoading}
            icon={<BoxesIcon />}
            label={t("dashboard.equipmentTotal")}
            value={equipmentTotal}
          />
          <StatCard
            loading={equipmentLoading}
            icon={<ActivityIcon />}
            label={t("dashboard.equipmentActive")}
            value={equipmentSummary?.active ?? 0}
          />
          <StatCard
            loading={equipmentLoading}
            icon={<WalletIcon />}
            label={t("dashboard.equipmentInvested")}
            value={
              equipmentSummary ? (
                <MoneyDisplay
                  amount={equipmentSummary.invested}
                  currency={equipmentSummary.base_currency}
                />
              ) : null
            }
            hint={equipmentSummary?.partial ? t("equipment.partial") : undefined}
          />
          <StatCard
            loading={equipmentLoading}
            icon={<TrendingUpIcon />}
            label={t("dashboard.equipmentDaily")}
            value={
              equipmentSummary ? (
                <MoneyDisplay
                  amount={equipmentSummary.daily}
                  currency={equipmentSummary.base_currency}
                />
              ) : null
            }
          />
        </div>

        {equipmentLoading ? (
          <Skeleton className="h-64 w-full" />
        ) : !hasEquipment ? (
          <Card>
            <CardContent>
              <EmptyState
                icon={<PackageIcon />}
                title={t("dashboard.equipmentEmpty")}
                action={
                  <Link
                    to="/equipment"
                    className="text-primary text-sm underline-offset-4 hover:underline"
                  >
                    {t("dashboard.equipmentAdd")}
                  </Link>
                }
                className="py-8"
              />
            </CardContent>
          </Card>
        ) : (
          <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
            <ChartCard
              className="lg:col-span-4"
              title={t("dashboard.statusTitle")}
              description={t("dashboard.statusHint")}
            >
              <div className="flex flex-col gap-4">
                <DonutChart
                  data={statusSlices}
                  height={160}
                  center={
                    <span className="flex flex-col items-center">
                      <span className="text-lg font-semibold tabular-nums">{equipmentTotal}</span>
                      <span className="text-muted-foreground text-[11px]">
                        {t("dashboard.equipmentTotal")}
                      </span>
                    </span>
                  }
                />
                <div className="flex flex-col gap-1.5">
                  {statusSlices.map((slice) => (
                    <div key={slice.key} className="flex items-center justify-between gap-3">
                      <span className="flex items-center gap-2 text-sm">
                        <span
                          className="size-2.5 rounded-full"
                          style={{ backgroundColor: slice.color }}
                          aria-hidden
                        />
                        {slice.name}
                      </span>
                      <span className="text-muted-foreground text-xs tabular-nums">
                        {t("dashboard.itemCount", { count: slice.value })}
                      </span>
                    </div>
                  ))}
                </div>
              </div>
            </ChartCard>

            <ChartCard
              className="lg:col-span-8"
              title={t("dashboard.categoriesTitle")}
              description={t("dashboard.categoriesHint")}
            >
              <BarList items={equipmentCategoryItems} />
            </ChartCard>

            <ChartCard
              className="lg:col-span-6"
              title={t("dashboard.ageTitle")}
              description={t("dashboard.ageHint")}
            >
              <ColumnChart data={ageData} />
            </ChartCard>

            <ChartCard
              className="lg:col-span-6"
              title={t("dashboard.lifespanTitle")}
              description={t("dashboard.lifespanHint")}
            >
              {lifespanItems.length > 0 ? (
                <RadialProgress
                  value={lifespanRatio}
                  caption={t("dashboard.lifespanCaption", { count: lifespanItems.length })}
                />
              ) : (
                <div className="text-muted-foreground flex h-[200px] items-center justify-center text-center text-sm">
                  {t("dashboard.lifespanEmpty")}
                </div>
              )}
            </ChartCard>

            <ChartCard
              className="lg:col-span-12"
              title={t("dashboard.equipmentTop")}
              action={
                <Link
                  to="/equipment"
                  className="text-muted-foreground hover:text-foreground text-xs font-normal"
                >
                  {t("dashboard.viewAll")}
                </Link>
              }
            >
              <div className="grid gap-2 sm:grid-cols-3">
                {topEquipment.map((item) => (
                  <Link
                    key={item.id}
                    to="/equipment"
                    className="hover:bg-accent flex items-center justify-between gap-3 rounded-lg border px-3 py-2.5 text-sm"
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      <CategoryIcon
                        name={equipmentCategoryById.get(item.category_id ?? "")?.icon}
                        className="text-muted-foreground size-4 shrink-0"
                      />
                      <span className="truncate">{item.name}</span>
                    </span>
                    <MoneyDisplay
                      amount={item.daily_cost}
                      currency={item.currency}
                      className="text-muted-foreground shrink-0 text-xs tabular-nums"
                    />
                  </Link>
                ))}
              </div>
            </ChartCard>
          </div>
        )}
      </section>
    </div>
  );
}

export const Component = DashboardPage;
