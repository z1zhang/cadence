import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { CreditCardIcon, PlusIcon, SearchIcon } from "lucide-react";

import { api } from "@/lib/api-client";
import { usePagination } from "@/hooks/use-pagination";
import { BillingCycleBadge, DateFormat, MoneyDisplay } from "@/components/data-display/money";
import { SubscriptionStatusBadge } from "@/components/data-display/StatusBadge";
import { Pagination } from "@/components/data-display/Pagination";
import { TableSkeleton } from "@/components/data-display/TableSkeleton";
import { EmptyState } from "@/components/feedback/EmptyState";
import { ErrorState } from "@/components/feedback/ErrorState";
import { RefreshButton } from "@/components/feedback/RefreshButton";
import { PageHeader } from "@/components/layout/PageHeader";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  TableStickyCell,
  TableActionCell,
} from "@/components/ui/table";

export function SubscriptionsPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [search, setSearch] = useState("");
  const { page, pageSize, setPage, setPageSize } = usePagination();

  const { data, isPending, isError, error, refetch, isFetching } = useQuery({
    queryKey: ["subscriptions", page, pageSize],
    queryFn: async () => {
      const { data, error } = await api.GET("/subscriptions", {
        params: {
          query: { sort_by: "next_billing_date", page, page_size: pageSize },
        },
      });
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });

  const subs = (data?.subscriptions ?? []).filter((s) =>
    s.name.toLowerCase().includes(search.toLowerCase()),
  );
  const total = data?.total ?? 0;

  return (
    <div className="flex flex-col gap-4">
      <PageHeader
        title={t("subscriptions.title")}
        description={total > 0 ? t("common.total", { count: total }) : undefined}
        actions={
          <>
            <RefreshButton onClick={() => void refetch()} fetching={isFetching} />
            <Button size="sm">
              <Link to="/subscriptions/new" className="flex items-center gap-1.5">
                <PlusIcon />
                {t("subscriptions.new")}
              </Link>
            </Button>
          </>
        }
      />

      <div className="flex items-center gap-2">
        <div className="relative max-w-xs flex-1">
          <SearchIcon
            className="text-muted-foreground absolute top-1/2 left-2.5 size-4 -translate-y-1/2"
            aria-hidden
          />
          <Input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder={t("subscriptions.search")}
            className="pl-8"
            aria-label={t("subscriptions.search")}
          />
        </div>
      </div>

      {/* Four mutually exclusive states in one bordered box (§6). */}
      <div className="overflow-hidden rounded-lg border">
        {isPending ? (
          <TableSkeleton cols={5} />
        ) : isError ? (
          <ErrorState
            message={String((error as { error?: { msg?: string } })?.error?.msg ?? error)}
            onRetry={() => void refetch()}
          />
        ) : subs.length === 0 ? (
          <EmptyState
            icon={<CreditCardIcon />}
            title={t("subscriptions.empty")}
            bordered={false}
            action={
              <Button variant="outline" size="sm">
                <Link to="/subscriptions/new">{t("subscriptions.new")}</Link>
              </Button>
            }
          />
        ) : (
          <Table>
            <TableHeader>
              <TableRow data-head="true">
                <TableStickyCell className="font-medium" corner="tl">
                  {t("subscriptions.columns.service")}
                </TableStickyCell>
                <TableHead>{t("subscriptions.columns.cycle")}</TableHead>
                <TableHead className="text-right">{t("subscriptions.columns.amount")}</TableHead>
                <TableHead>{t("subscriptions.columns.nextBilling")}</TableHead>
                <TableActionCell corner="tr">
                  {t("subscriptions.columns.status")}
                </TableActionCell>
              </TableRow>
            </TableHeader>
            <TableBody>
              {subs.map((s, i) => (
                <TableRow
                  key={s.id}
                  className="cursor-pointer"
                  onClick={() => void navigate(`/subscriptions/${s.id}`)}
                >
                  <TableStickyCell corner={i === subs.length - 1 ? "bl" : undefined}>
                    <span className="font-medium">{s.name}</span>
                    {s.cancel_at_period_end && (
                      <span className="text-amber-600 dark:text-amber-400 ml-2 text-xs">
                        {t("subscriptions.cancelsAtPeriodEnd")}
                      </span>
                    )}
                  </TableStickyCell>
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
                  <TableActionCell corner={i === subs.length - 1 ? "br" : undefined}>
                    <SubscriptionStatusBadge status={s.status} />
                  </TableActionCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </div>

      {total > 0 && (
        <Pagination
          page={page}
          pageSize={pageSize}
          total={total}
          onPage={setPage}
          onPageSize={(s) => {
            setPageSize(s);
            setPage(1);
          }}
        />
      )}
    </div>
  );
}

export const Component = SubscriptionsPage;
