import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { CreditCardIcon, PlusIcon, SearchIcon } from "lucide-react";

import { api } from "@/api/client";
import { EmptyState } from "@/components/empty-state";
import { BillingCycleBadge, DateFormat, MoneyDisplay, SubscriptionStatusBadge } from "@/components/money";
import { PageHeader, PageHeaderContent } from "@/components/page-header";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";

export function SubscriptionsPage() {
  const { t } = useTranslation();
  const [search, setSearch] = useState("");

  const { data, isLoading } = useQuery({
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
    <div className="flex flex-col gap-6">
      <PageHeader>
        <PageHeaderContent
          title={t("subscriptions.title")}
          description={data ? t("common.total", { count: data.total }) : undefined}
        />
        <div className="flex items-center gap-2">
          <div className="relative">
            <SearchIcon className="text-muted-foreground absolute top-1/2 left-2.5 size-4 -translate-y-1/2" aria-hidden />
            <Input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t("subscriptions.search")}
              className="w-48 pl-8"
              aria-label={t("subscriptions.search")}
            />
          </div>
          <Link
            to="/subscriptions/new"
            className="bg-primary text-primary-foreground hover:bg-primary/90 inline-flex h-9 items-center justify-center gap-1.5 rounded-md px-4 text-sm font-medium shadow-xs transition-colors"
          >
            <PlusIcon aria-hidden />
            {t("subscriptions.new")}
          </Link>
        </div>
      </PageHeader>

      <Card className="gap-0 overflow-hidden py-0">
        {isLoading ? (
          <div className="flex flex-col gap-2 p-4">
            {[0, 1, 2, 3].map((i) => <Skeleton key={i} className="h-12 w-full" />)}
          </div>
        ) : subs.length === 0 ? (
          <EmptyState
            icon={<CreditCardIcon />}
            title={t("subscriptions.empty")}
            action={
              <Button variant="outline" size="sm">
                <Link to="/subscriptions/new">{t("subscriptions.new")}</Link>
              </Button>
            }
          />
        ) : (
          <Table>
            <TableHeader>
              <TableRow className="hover:bg-transparent">
                <TableHead>{t("subscriptions.columns.service")}</TableHead>
                <TableHead>{t("subscriptions.columns.cycle")}</TableHead>
                <TableHead className="text-right">{t("subscriptions.columns.amount")}</TableHead>
                <TableHead>{t("subscriptions.columns.nextBilling")}</TableHead>
                <TableHead>{t("subscriptions.columns.status")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {subs.map((s) => (
                <TableRow key={s.id}>
                  <TableCell>
                    <Link
                      to="/subscriptions/$id"
                      params={{ id: s.id }}
                      className="font-medium underline-offset-4 hover:underline"
                    >
                      {s.name}
                    </Link>
                    {s.cancel_at_period_end && (
                      <span className="text-amber-600 dark:text-amber-400 ml-2 text-xs">
                        {t("subscriptions.cancelsAtPeriodEnd")}
                      </span>
                    )}
                  </TableCell>
                  <TableCell>
                    <BillingCycleBadge interval={s.billing_interval} unit={s.billing_unit} />
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    <MoneyDisplay amount={s.amount} currency={s.currency} />
                  </TableCell>
                  <TableCell className="text-muted-foreground">
                    {s.next_billing_date ? (
                      <DateFormat date={s.next_billing_date} />
                    ) : (
                      t("subscriptions.none")
                    )}
                  </TableCell>
                  <TableCell>
                    <SubscriptionStatusBadge status={s.status} />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </Card>
    </div>
  );
}
