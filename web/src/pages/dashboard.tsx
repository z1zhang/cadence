import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { AlertTriangle, CreditCard, TrendingUp, Wallet } from "lucide-react";

import { api } from "@/api/client";
import { Card, CardHeader, Badge } from "@/components/ui";
import { MoneyDisplay, DateFormat } from "@/components/money";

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

function StatTile({ icon, label, value, hint }: {
  icon: React.ReactNode;
  label: string;
  value: React.ReactNode;
  hint?: string;
}) {
  return (
    <Card className="p-4">
      <div className="flex items-center gap-2 text-muted-foreground">
        {icon}
        <span className="text-sm">{label}</span>
      </div>
      <div className="mt-2 text-2xl font-semibold tabular-nums">{value}</div>
      {hint && <div className="mt-1 text-xs text-muted-foreground">{hint}</div>}
    </Card>
  );
}

/** Simple CSS bar chart — no chart library needed for 12 data points. */
function MonthBars({ data, tone }: {
  data: { month: string; value: number }[];
  tone: "actual" | "forecast";
}) {
  if (data.length === 0) {
    return <p className="px-5 py-8 text-center text-sm text-muted-foreground">—</p>;
  }
  const max = Math.max(...data.map((d) => d.value), 1);
  return (
    <div className="flex h-36 items-end gap-1 px-5 pb-4 pt-2">
      {data.map((d) => (
        <div key={d.month} className="group relative flex h-full flex-1 items-end">
          <div
            className={`w-full rounded-t ${
              tone === "actual"
                ? "bg-foreground/80 group-hover:bg-foreground"
                : "bg-foreground/30 group-hover:bg-foreground/50"
            }`}
            style={{ height: `${Math.max((d.value / max) * 100, 2)}%` }}
            title={`${d.month}: ${d.value}`}
          />
          <span className="absolute -bottom-5 left-1/2 -translate-x-1/2 text-[10px] text-muted-foreground">
            {d.month.slice(2)}
          </span>
        </div>
      ))}
    </div>
  );
}

export function DashboardPage() {
  const { t } = useTranslation();

  const { data, isLoading, isError } = useQuery({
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
      return data;
    },
  });

  if (isLoading) return <p className="text-sm text-muted-foreground">{t("common.loading")}</p>;
  if (isError || !data) {
    return <p className="text-sm text-destructive">{t("common.error")}</p>;
  }

  const currencyList = (m: Record<string, string>) =>
    Object.entries(m).map(([cur, amt]) => ({ cur, amt }));

  const actualBars = data.actual.by_month.map((m) => ({
    month: m.month,
    value: Number(m.total),
  }));
  const forecastBars = data.forecast.by_month.map((m) => ({
    month: m.month,
    value: Object.values(m.by_currency).reduce((s, v) => s + Number(v), 0),
  }));

  return (
    <div className="flex flex-col gap-4">
      <h1 className="text-xl font-semibold">{t("dashboard.title")}</h1>

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <StatTile
          icon={<Wallet className="h-4 w-4" aria-hidden />}
          label={t("dashboard.totalSpent")}
          value={<MoneyDisplay amount={data.actual.total_spent} currency={data.actual.base_currency} />}
          hint={t("dashboard.totalSpentHint", { currency: data.actual.base_currency })}
        />
        <StatTile
          icon={<TrendingUp className="h-4 w-4" aria-hidden />}
          label={t("dashboard.monthlyCost")}
          value={
            currencyList(data.forecast.monthly_cost_by_currency).length > 0 ? (
              currencyList(data.forecast.monthly_cost_by_currency).map(({ cur, amt }) => (
                <div key={cur} className="tabular-nums">
                  <MoneyDisplay amount={amt} currency={cur} />
                </div>
              ))
            ) : (
              "—"
            )
          }
          hint={t("dashboard.monthlyCostHint")}
        />
        <StatTile
          icon={<CreditCard className="h-4 w-4" aria-hidden />}
          label={t("dashboard.liveSubscriptions")}
          value={data.live_subscriptions}
        />
        <StatTile
          icon={<AlertTriangle className="h-4 w-4" aria-hidden />}
          label={t("dashboard.expiringSoon")}
          value={data.expiring_soon}
          hint={t("dashboard.expiringSoonHint")}
        />
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader title={t("dashboard.actualByMonth")} description={t("dashboard.actualHint", { currency: data.actual.base_currency })} />
          <MonthBars data={actualBars} tone="actual" />
        </Card>
        <Card>
          <CardHeader title={t("dashboard.forecastByMonth")} description={t("dashboard.forecastHint")} />
          <MonthBars data={forecastBars} tone="forecast" />
        </Card>
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader title={t("dashboard.upcoming")} />
          <div className="px-2">
            {(upcoming.data?.subscriptions ?? [])
              .filter((s) => s.next_billing_date)
              .slice(0, 5)
              .map((s) => (
                <Link
                  key={s.id}
                  to="/subscriptions/$id"
                  params={{ id: s.id }}
                  className="flex items-center justify-between border-b border-border px-3 py-2.5 text-sm last:border-0 hover:bg-accent"
                >
                  <span className="font-medium">{s.name}</span>
                  <span className="flex items-center gap-3 text-muted-foreground">
                    <MoneyDisplay amount={s.amount} currency={s.currency} />
                    <DateFormat date={s.next_billing_date!} />
                  </span>
                </Link>
              ))}
            {(upcoming.data?.subscriptions ?? []).filter((s) => s.next_billing_date).length === 0 && (
              <p className="px-3 py-6 text-center text-sm text-muted-foreground">—</p>
            )}
          </div>
        </Card>

        <Card>
          <CardHeader title={t("dashboard.byCategory")} />
          <div className="px-2">
            {Object.entries(data.actual.by_category).map(([cat, total]) => (
              <div
                key={cat}
                className="flex items-center justify-between border-b border-border px-3 py-2.5 text-sm last:border-0"
              >
                <Badge tone="muted">{cat}</Badge>
                <MoneyDisplay amount={total} currency={data.actual.base_currency} className="tabular-nums" />
              </div>
            ))}
            {Object.keys(data.actual.by_category).length === 0 && (
              <p className="px-3 py-6 text-center text-sm text-muted-foreground">—</p>
            )}
          </div>
        </Card>
      </div>
    </div>
  );
}
