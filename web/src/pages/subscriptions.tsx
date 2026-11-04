import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";

import { api } from "@/api/client";
import { Card, Input } from "@/components/ui";
import {
  BillingCycleBadge,
  DateFormat,
  MoneyDisplay,
  SubscriptionStatusBadge,
} from "@/components/money";

export function SubscriptionsPage() {
  const [search, setSearch] = useState("");

  const { data, isLoading, isError, error } = useQuery({
    queryKey: ["subscriptions"],
    queryFn: async () => {
      const { data, error } = await api.GET("/subscriptions", {
        params: { query: { sort_by: "next_billing_date", page_size: 100 } },
      });
      if (error) throw error;
      return data;
    },
  });

  const subs = (data?.subscriptions ?? []).filter((s) =>
    s.name.toLowerCase().includes(search.toLowerCase()),
  );

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold">Subscriptions</h1>
          <p className="text-sm text-muted-foreground">
            {data ? `${data.total} total` : "…"}
          </p>
        </div>
        <div className="flex gap-2">
          <Input
            placeholder="Search…"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            className="w-48"
            aria-label="Search subscriptions"
          />
          <Link
            to="/subscriptions/new"
            className="inline-flex h-9 items-center justify-center gap-1.5 rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground hover:opacity-90"
          >
            <Plus className="h-4 w-4" aria-hidden />
            New
          </Link>
        </div>
      </div>

      {isLoading && <p className="text-sm text-muted-foreground">Loading…</p>}
      {isError && (
        <p className="text-sm text-destructive">Failed to load: {String(error)}</p>
      )}

      {data && (
        <Card>
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-border text-left text-muted-foreground">
                <th className="px-4 py-3 font-medium">Service</th>
                <th className="px-4 py-3 font-medium">Cycle</th>
                <th className="px-4 py-3 text-right font-medium">Amount</th>
                <th className="px-4 py-3 font-medium">Next billing</th>
                <th className="px-4 py-3 font-medium">Status</th>
              </tr>
            </thead>
            <tbody>
              {subs.length === 0 && (
                <tr>
                  <td
                    colSpan={5}
                    className="px-4 py-8 text-center text-muted-foreground"
                  >
                    {data.total === 0
                      ? "No subscriptions yet — add your first one."
                      : "No matches."}
                  </td>
                </tr>
              )}
              {subs.map((s) => (
                <tr key={s.id} className="border-b border-border last:border-0">
                  <td className="px-4 py-3">
                    <Link
                      to="/subscriptions/$id"
                      params={{ id: s.id }}
                      className="font-medium hover:underline underline-offset-4"
                    >
                      {s.name}
                    </Link>
                  </td>
                  <td className="px-4 py-3">
                    <BillingCycleBadge interval={s.billing_interval} unit={s.billing_unit} />
                  </td>
                  <td className="px-4 py-3 text-right">
                    <MoneyDisplay amount={s.amount} currency={s.currency} />
                  </td>
                  <td className="px-4 py-3">
                    {s.next_billing_date ? (
                      <DateFormat date={s.next_billing_date} />
                    ) : (
                      <span className="text-muted-foreground">—</span>
                    )}
                    {s.cancel_at_period_end && (
                      <span className="ml-2 text-xs text-amber-600 dark:text-amber-400">
                        cancels at period end
                      </span>
                    )}
                  </td>
                  <td className="px-4 py-3">
                    <SubscriptionStatusBadge status={s.status} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      )}
    </div>
  );
}
