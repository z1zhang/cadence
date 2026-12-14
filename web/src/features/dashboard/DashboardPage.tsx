import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import {
  AlertTriangleIcon,
  ArrowRightIcon,
  CreditCardIcon,
  PackageIcon,
  TrendingUpIcon,
  WalletIcon,
} from "lucide-react";

import { api } from "@/lib/api-client";
import { useCategories } from "@/hooks/use-categories";
import { EmptyState } from "@/components/feedback/EmptyState";
import { MoneyDisplay, DateFormat } from "@/components/data-display/money";
import { CategoryIcon } from "@/components/data-display/CategoryIcon";
import { MonthChart } from "@/components/data-display/MonthChart";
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
  const { data: categories = [] } = useCategories("subscription");
  // Analytics returns category ids; the icon lives on the category itself.
  const iconById = new Map(categories.map((c) => [c.id, c.icon]));

  const { data, isLoading } = useQuery({
    queryKey: ["analytics", "overview"],
    queryFn: async () => {
      const { data, error } = await api.GET("/analytics/overview");
      if (error) throw error;
      return data as Overview;
    },
  });

  // Equipment overview lives here now (moved off the equipment page).
  const equipment = useQuery({
    queryKey: ["equipment", "overview"],
    queryFn: async () => {
      const { data, error } = await api.GET("/equipment", {
        params: { query: { sort: "daily_desc" } },
      });
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });
  const equipmentItems = equipment.data?.equipment ?? [];
  const equipmentSummary = equipment.data?.summary;
  const topEquipment = equipmentItems.slice(0, 3);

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

  // Manual-renew subscriptions have no next_billing_date, but their period
  // end is exactly the date the user must decide on — use it as the
  // "renew by" date so they show up here too.
  const upcomingItems = (upcoming.data?.subscriptions ?? [])
    .map((s) => ({ sub: s, at: s.next_billing_date ?? s.current_period_end }))
    .filter((x): x is { sub: (typeof x)["sub"]; at: string } => !!x.at)
    .sort((a, b) => Date.parse(a.at) - Date.parse(b.at))
    .slice(0, 5);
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

      {/* Equipment overview: counts + money, plus the priciest per day. */}
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <PackageIcon className="size-4" aria-hidden />
            {t("dashboard.equipmentTitle")}
            <Link
              to="/equipment"
              className="text-muted-foreground hover:text-foreground ml-auto text-xs font-normal"
            >
              {t("dashboard.viewAll")}
            </Link>
          </CardTitle>
          {equipmentSummary ? (
            <CardDescription>
              {t("dashboard.equipmentHint", {
                active: equipmentSummary.active,
                retired: equipmentSummary.retired,
              })}
              {equipmentSummary.partial ? ` · ${t("equipment.partial")}` : null}
            </CardDescription>
          ) : null}
        </CardHeader>
        <CardContent>
          {equipment.isLoading ? (
            <Skeleton className="h-20 w-full" />
          ) : equipmentItems.length === 0 ? (
            <EmptyState
              icon={<PackageIcon />}
              title={t("dashboard.equipmentEmpty")}
              action={
                <Link to="/equipment" className="text-primary text-sm underline-offset-4 hover:underline">
                  {t("dashboard.equipmentAdd")}
                </Link>
              }
              className="py-8"
            />
          ) : (
            <div className="grid gap-6 sm:grid-cols-2 lg:grid-cols-4">
              <div className="flex flex-col gap-1">
                <span className="text-muted-foreground text-xs">{t("dashboard.equipmentInvested")}</span>
                <span className="text-lg font-semibold tabular-nums">
                  {equipmentSummary ? (
                    <MoneyDisplay
                      amount={equipmentSummary.invested}
                      currency={equipmentSummary.base_currency}
                    />
                  ) : (
                    "—"
                  )}
                </span>
              </div>
              <div className="flex flex-col gap-1">
                <span className="text-muted-foreground text-xs">{t("dashboard.equipmentDaily")}</span>
                <span className="text-lg font-semibold tabular-nums">
                  {equipmentSummary ? (
                    <MoneyDisplay
                      amount={equipmentSummary.daily}
                      currency={equipmentSummary.base_currency}
                    />
                  ) : (
                    "—"
                  )}
                </span>
              </div>
              <div className="flex flex-col gap-1 sm:col-span-2">
                <span className="text-muted-foreground text-xs">{t("dashboard.equipmentTop")}</span>
                <div className="flex flex-col gap-1">
                  {topEquipment.map((e) => (
                    <Link
                      key={e.id}
                      to="/equipment"
                      className="hover:text-foreground flex items-center justify-between gap-4 text-sm"
                    >
                      <span className="truncate">{e.name}</span>
                      <MoneyDisplay
                        amount={e.daily_cost}
                        currency={e.currency}
                        className="text-muted-foreground tabular-nums"
                      />
                    </Link>
                  ))}
                </div>
              </div>
            </div>
          )}
        </CardContent>
      </Card>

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
                {upcomingItems.map(({ sub: s, at }) => (
                  <Link
                    key={s.id}
                    to={`/subscriptions?view=${s.id}`}
                    className="hover:bg-accent flex items-center justify-between border-b px-6 py-2.5 text-sm last:border-0"
                  >
                    <span className="font-medium">{s.name}</span>
                    <span className="text-muted-foreground flex items-center gap-3 tabular-nums">
                      <MoneyDisplay amount={s.amount} currency={s.currency} />
                      {s.auto_renew ? <AutoRenewBadge /> : <ManualRenewBadge />}
                      <DateFormat date={at} />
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
            ) : (data?.actual.by_category ?? []).length === 0 ? (
              <EmptyState title="—" className="py-10" />
            ) : (
              <div className="flex flex-col">
                {(data?.actual.by_category ?? []).map((row) => {
                  const content = (
                    <>
                      <Badge variant="muted">
                        {row.id ? (
                          <CategoryIcon name={iconById.get(row.id)} className="size-3.5" />
                        ) : null}
                        {row.id
                          ? row.parent_name
                            ? `${row.parent_name} · ${row.name}`
                            : row.name
                          : t("dashboard.uncategorized")}
                      </Badge>
                      <MoneyDisplay
                        amount={row.total}
                        currency={data!.actual.base_currency}
                        className="tabular-nums"
                      />
                    </>
                  );
                  return row.id ? (
                    <Link
                      key={row.id}
                      to={`/subscriptions?category=${row.id}`}
                      className="hover:bg-accent flex items-center justify-between border-b px-6 py-2.5 text-sm last:border-0"
                    >
                      {content}
                    </Link>
                  ) : (
                    <div
                      key="uncategorized"
                      className="flex items-center justify-between border-b px-6 py-2.5 text-sm last:border-0"
                    >
                      {content}
                    </div>
                  );
                })}
              </div>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}

export const Component = DashboardPage;
