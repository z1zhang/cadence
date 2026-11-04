import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import {
  AlertTriangleIcon,
  ArrowRightIcon,
  CreditCardIcon,
  TrendingUpIcon,
  WalletIcon,
} from "lucide-react";

import { api } from "@/lib/api-client";
import { EmptyState } from "@/components/feedback/EmptyState";
import { MoneyDisplay, DateFormat } from "@/components/data-display/money";
import { MonthChart } from "@/components/data-display/MonthChart";
import { PageHeader } from "@/components/layout/PageHeader";
import { StatCard } from "@/components/data-display/StatCard";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";

type Overview = {
  actual: {
    total_spent: string;
    by_month: { month: string; total: string }[];
    by_category: Record<string, string>;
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

export function DashboardPage() {
  const { t } = useTranslation();

  const { data, isLoading } = useQuery({
    queryKey: ["analytics", "overview"],
    queryFn: async () => {
      const { data, error } = await api.GET("/analytics/overview");
      if (error) throw error;
      return data as Overview;
    },
  });

  const upcoming = useQuery({
    queryKey: ["subscriptions", "upcoming"],
    queryFn: async () => {
      const { data, error } = await api.GET("/subscriptions", {
        params: { query: { sort_by: "next_billing_date", page_size: 5 } },
      });
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });

  const upcomingItems = (upcoming.data?.subscriptions ?? []).filter((s) => s.next_billing_date);
  const monthlyEntries = Object.entries(data?.forecast.monthly_cost_by_currency ?? {});
  const actualBars = (data?.actual.by_month ?? []).map((m) => ({
    month: m.month,
    value: Number(m.total),
    label: m.total,
  }));
  const forecastBars = (data?.forecast.by_month ?? []).map((m) => ({
    month: m.month,
    value: Object.values(m.by_currency).reduce((s, v) => s + Number(v), 0),
    label: Object.entries(m.by_currency)
      .map(([cur, v]) => `${cur} ${v}`)
      .join(" · "),
  }));

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={t("dashboard.title")}
        description={t("dashboard.subtitle")}
      />

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard
          loading={isLoading}
          icon={<WalletIcon />}
          label={t("dashboard.totalSpent")}
          value={
            data ? (
              <MoneyDisplay amount={data.actual.total_spent} currency={data.actual.base_currency} />
            ) : null
          }
          hint={data ? t("dashboard.totalSpentHint", { currency: data.actual.base_currency }) : undefined}
        />
        <StatCard
          loading={isLoading}
          icon={<TrendingUpIcon />}
          label={t("dashboard.monthlyCost")}
          value={data ? <MultiCurrencyAmount entries={monthlyEntries} /> : null}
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

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>{t("dashboard.actualByMonth")}</CardTitle>
            <CardDescription>
              {data
                ? t("dashboard.actualHint", { currency: data.actual.base_currency })
                : undefined}
            </CardDescription>
          </CardHeader>
          <CardContent>
            {isLoading ? <Skeleton className="h-56 w-full" /> : (
              <MonthChart data={actualBars} colorToken="var(--color-chart-1)" />
            )}
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>{t("dashboard.forecastByMonth")}</CardTitle>
            <CardDescription>{t("dashboard.forecastHint")}</CardDescription>
          </CardHeader>
          <CardContent>
            {isLoading ? <Skeleton className="h-56 w-full" /> : (
              <MonthChart data={forecastBars} colorToken="var(--color-chart-2)" />
            )}
          </CardContent>
        </Card>
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>{t("dashboard.upcoming")}</CardTitle>
          </CardHeader>
          <CardContent className="px-0">
            {upcoming.isLoading ? (
              <div className="flex flex-col gap-2 px-6">
                {[0, 1, 2].map((i) => <Skeleton key={i} className="h-9 w-full" />)}
              </div>
            ) : upcomingItems.length === 0 ? (
              <EmptyState
                icon={<CreditCardIcon />}
                title={t("dashboard.upcomingEmpty")}
                className="py-10"
              />
            ) : (
              <div className="flex flex-col">
                {upcomingItems.map((s) => (
                  <Link
                    key={s.id}
                    to={`/subscriptions/${s.id}`}
                    className="hover:bg-accent flex items-center justify-between border-b px-6 py-2.5 text-sm last:border-0"
                  >
                    <span className="font-medium">{s.name}</span>
                    <span className="text-muted-foreground flex items-center gap-3 tabular-nums">
                      <MoneyDisplay amount={s.amount} currency={s.currency} />
                      <DateFormat date={s.next_billing_date!} />
                      <ArrowRightIcon className="size-3.5" aria-hidden />
                    </span>
                  </Link>
                ))}
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>{t("dashboard.byCategory")}</CardTitle>
          </CardHeader>
          <CardContent className="px-0">
            {isLoading ? (
              <div className="flex flex-col gap-2 px-6">
                {[0, 1, 2].map((i) => <Skeleton key={i} className="h-9 w-full" />)}
              </div>
            ) : Object.keys(data?.actual.by_category ?? {}).length === 0 ? (
              <EmptyState title="—" className="py-10" />
            ) : (
              <div className="flex flex-col">
                {Object.entries(data?.actual.by_category ?? {}).map(([cat, total]) => (
                  <div
                    key={cat}
                    className="flex items-center justify-between border-b px-6 py-2.5 text-sm last:border-0"
                  >
                    <Badge variant="muted">{cat}</Badge>
                    <MoneyDisplay
                      amount={total}
                      currency={data!.actual.base_currency}
                      className="tabular-nums"
                    />
                  </div>
                ))}
              </div>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}

export const Component = DashboardPage;
