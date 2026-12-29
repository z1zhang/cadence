import { useEffect, useState } from "react";
import { useSearchParams } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import {
  ArchiveIcon,
  CreditCardIcon,
  PencilIcon,
  PlusIcon,
  RotateCcwIcon,
  SearchIcon,
  Trash2Icon,
} from "lucide-react";

import { api, errorText, type Subscription } from "@/lib/api-client";
import { dictionaryLabel as categoryLabel, useDictionary } from "@/hooks/use-dictionary";
import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { usePagination } from "@/hooks/use-pagination";
import { BillingCycleBadge, DateFormat, MoneyDisplay } from "@/components/data-display/money";
import {
  AutoRenewBadge,
  ManualRenewBadge,
  SubscriptionStatusBadge,
} from "@/components/data-display/StatusBadge";
import { Pagination } from "@/components/data-display/Pagination";
import { TableSkeleton } from "@/components/data-display/TableSkeleton";
import { ViewModeToggle } from "@/components/data-display/ViewModeToggle";
import { EntityIcon } from "@/components/data-display/EntityIcon";
import { CategoryFilter } from "@/components/data-display/CategoryFilter";
import { TagBadges } from "@/components/data-display/TagBadges";
import { ArchivedToggle, type ArchiveScope } from "@/components/data-display/ArchivedToggle";
import { useViewMode } from "@/hooks/use-view-mode";
import { useSortPreference } from "@/hooks/use-sort-preference";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { ConfirmDialog } from "@/components/feedback/ConfirmDialog";
import { EmptyState } from "@/components/feedback/EmptyState";
import { ErrorState } from "@/components/feedback/ErrorState";
import { RefreshButton } from "@/components/feedback/RefreshButton";
import { PageHeader } from "@/components/layout/PageHeader";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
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
import { SubscriptionDetailDialog } from "./SubscriptionDetailDialog";
import { SubscriptionForm, type SubscriptionFormValues } from "./SubscriptionForm";
import { SubscriptionGantt } from "./SubscriptionGantt";

const SORTS = ["next_billing_date", "created_at_desc", "amount_desc", "amount", "name"] as const;
type Sort = (typeof SORTS)[number];
const DEFAULT_SORT: Sort = "next_billing_date";

function nextRenewalDate(s: Subscription) {
  return s.paid_through_date ?? s.next_billing_date ?? s.current_period_end;
}

function hasPrepaidCoverage(s: Subscription) {
  return (
    !!s.paid_through_date &&
    !!s.current_period_end &&
    Date.parse(s.paid_through_date) > Date.parse(s.current_period_end)
  );
}

export function SubscriptionPage() {
  const { t } = useTranslation();
  const [searchParams, setSearchParams] = useSearchParams();
  // The detail drawer is local UI state: clicking a row must not rewrite
  // the address bar. A ?view=<id> deep link (notification, legacy URL) is
  // consumed once into this state and then removed from the URL.
  const [detailId, setDetailId] = useState<string | null>(null);
  useEffect(() => {
    const fromUrl = searchParams.get("view");
    if (!fromUrl) return;
    setDetailId(fromUrl);
    const next = new URLSearchParams(searchParams);
    next.delete("view");
    setSearchParams(next, { replace: true });
  }, [searchParams, setSearchParams]);
  const [search, setSearch] = useState("");
  const debouncedSearch = useDebouncedValue(search.trim());
  const [statusScope, setStatusScope] = useState<ArchiveScope>("active");
  const archivedOnly = statusScope === "archived";
  // Deep link from the categories page / dashboard: ?category=<id>. The
  // filter is multi-select, so the parameter repeats for extra ids.
  const categoryIds = searchParams.getAll("category");
  const setCategoryIds = (ids: string[]) => {
    const next = new URLSearchParams(searchParams);
    next.delete("category");
    for (const id of ids) next.append("category", id);
    setSearchParams(next, { replace: true });
    setPage(1);
  };
  const [createOpen, setCreateOpen] = useState(false);
  const [editTarget, setEditTarget] = useState<Subscription | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<Subscription | null>(null);
  const [archiveTarget, setArchiveTarget] = useState<Subscription | null>(null);
  const queryClient = useQueryClient();
  const { page, pageSize, setPage, setPageSize } = usePagination();
  // List vs cards; the choice is remembered per page.
  const [view, setView] = useViewMode("subscriptions");
  const [sort, setSort] = useSortPreference<Sort>("subscriptions", DEFAULT_SORT, SORTS);
  const { data: dictionary = [] } = useDictionary();
  const categories = dictionary.filter((item) => item.kind === "subscription_category");
  const categoryIconById = new Map(categories.map((c) => [c.id, c.icon]));

  const { data, isPending, isError, error, refetch, isFetching } = useQuery({
    queryKey: ["subscriptions", page, pageSize, statusScope, debouncedSearch, categoryIds, sort],
    queryFn: async () => {
      const { data, error } = await api.GET("/subscriptions", {
        params: {
          query: {
            sort_by: sort,
            page,
            page_size: pageSize,
            ...(statusScope === "archived"
              ? { archived: true }
              : statusScope === "all"
                ? { include_archived: true }
                : {}),
            ...(debouncedSearch ? { q: debouncedSearch } : {}),
            ...(categoryIds.length ? { category_id: categoryIds } : {}),
          },
        },
      });
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });

  // Filtering happens on the server (q), so it covers every page — not
  // just the rows that happen to be loaded.
  const subs = data?.subscriptions ?? [];
  const total = data?.total ?? 0;

  const create = useMutation({
    mutationFn: async (values: SubscriptionFormValues) => {
      const { record_payment, ...rest } = values;
      const body: Record<string, unknown> = {
        ...rest,
        billing_interval: Number(values.billing_interval),
      };
      if (!values.next_billing_date) delete body.next_billing_date;
      if (!values.trial_end) delete body.trial_end;
      if (!values.notes) delete body.notes;
      if (!values.website_url) delete body.website_url;
      if (!values.management_url) delete body.management_url;
      if (!values.logo_url) {
        delete body.logo_url;
        delete body.logo_provider;
        delete body.logo_slug;
      }
      const { data, error } = await api.POST("/subscriptions", { body });
      if (error) throw error;

      // Optional first payment. It is a separate ledger entry, so a failure
      // here must not hide the fact that the subscription was created.
      let paymentError: string | null = null;
      const created = data.subscription;
      if (record_payment && created) {
        const { error: payError } = await api.POST("/payments", {
          body: {
            subscription_id: created.id,
            amount: created.amount,
            currency: created.currency,
            paid_at: created.start_date.slice(0, 10),
          },
        });
        if (payError) paymentError = errorText(payError);
      }
      return { data, paymentError };
    },
    onSuccess: ({ paymentError }) => {
      if (paymentError) {
        toast.error(t("subscriptionForm.createPaymentFailed", { message: paymentError }));
      } else {
        toast.success(t("toast.subscriptionCreated"));
      }
      void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
      void queryClient.invalidateQueries({ queryKey: ["dictionary"] });
      void queryClient.invalidateQueries({ queryKey: ["payments"] });
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
      setCreateOpen(false);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const update = useMutation({
    mutationFn: async (values: { id: string; form: SubscriptionFormValues }) => {
      const body: Record<string, unknown> = {
        ...values.form,
        billing_interval: Number(values.form.billing_interval),
      };
      const { data, error } = await api.PATCH("/subscriptions/{id}", {
        params: { path: { id: values.id } },
        body,
      });
      if (error) throw error;
      return data;
    },
    onSuccess: () => {
      toast.success(t("toast.subscriptionSaved"));
      void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
      void queryClient.invalidateQueries({ queryKey: ["dictionary"] });
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
      setEditTarget(null);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const restore = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.POST("/subscriptions/{id}/restore", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
      void queryClient.invalidateQueries({ queryKey: ["dictionary"] });
      toast.success(t("toast.restored"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const archive = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.POST("/subscriptions/{id}/archive", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
      void queryClient.invalidateQueries({ queryKey: ["dictionary"] });
      toast.success(t("toast.archived"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const remove = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/subscriptions/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
      void queryClient.invalidateQueries({ queryKey: ["dictionary"] });
      toast.success(t("toast.deleted"));
      setDeleteTarget(null);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const isArchivedStatus = (s: Subscription) =>
    s.status === "cancelled" || s.status === "expired";

  // Shared by the table rows and the card view.
  const actionsFor = (s: Subscription) => (
<div className="flex justify-end gap-1">
  {!isArchivedStatus(s) && (
    <>
      <Tooltip>
        <TooltipTrigger asChild>
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={t("subscriptions.edit")}
            onClick={(e) => {
              e.stopPropagation();
              setEditTarget(s);
            }}
          >
            <PencilIcon className="size-4" />
          </Button>
        </TooltipTrigger>
        <TooltipContent>{t("subscriptions.edit")}</TooltipContent>
      </Tooltip>
      <Tooltip>
        <TooltipTrigger asChild>
          <Button
            variant="ghost"
            size="icon-sm"
            disabled={archive.isPending}
            aria-label={t("subscriptions.archive")}
            onClick={(e) => {
              e.stopPropagation();
              setArchiveTarget(s);
            }}
          >
            <ArchiveIcon className="size-4" />
          </Button>
        </TooltipTrigger>
        <TooltipContent>{t("subscriptions.archive")}</TooltipContent>
      </Tooltip>
    </>
  )}
  {isArchivedStatus(s) && (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button
          variant="ghost"
          size="icon-sm"
          disabled={restore.isPending}
          aria-label={t("subscriptions.restore")}
          onClick={(e) => {
            e.stopPropagation();
            restore.mutate(s.id);
          }}
        >
          <RotateCcwIcon className="size-4" />
        </Button>
      </TooltipTrigger>
      <TooltipContent>{t("subscriptions.restore")}</TooltipContent>
    </Tooltip>
  )}
  <Tooltip>
    <TooltipTrigger asChild>
      <Button
        variant="destructive-ghost"
        size="icon-sm"
        disabled={remove.isPending}
        aria-label={t("subscriptions.delete")}
        onClick={(e) => {
          e.stopPropagation();
          setDeleteTarget(s);
        }}
      >
        <Trash2Icon />
      </Button>
    </TooltipTrigger>
    <TooltipContent>{t("subscriptions.delete")}</TooltipContent>
  </Tooltip>
</div>
  );

  return (
    <div className="flex flex-col gap-4">
      <PageHeader
        title={t("subscriptions.title")}
        actions={
          <>
            <RefreshButton onClick={() => void refetch()} fetching={isFetching} />
            {!archivedOnly && (
              <Button size="sm" onClick={() => setCreateOpen(true)}>
                <PlusIcon />
                {t("subscriptions.new")}
              </Button>
            )}
          </>
        }
      />

          <div className="flex flex-wrap items-center gap-2">
            <div className="relative min-w-0 max-w-xs flex-1">
              <SearchIcon
                className="text-muted-foreground absolute top-1/2 left-2.5 size-4 -translate-y-1/2"
                aria-hidden
              />
              <Input
                value={search}
                onChange={(e) => {
                  setSearch(e.target.value);
                  setPage(1);
                }}
                placeholder={t("subscriptions.search")}
                className="pl-8"
                aria-label={t("subscriptions.search")}
              />
            </div>
            <div className="ml-auto flex flex-wrap items-center justify-end gap-2">
              <ArchivedToggle
                value={statusScope}
                onChange={(next) => {
                  setStatusScope(next);
                  setPage(1);
                }}
                allLabel={t("common.all")}
                activeLabel={t("subscriptions.filterActive")}
                archivedLabel={t("subscriptions.filterArchived")}
                activeHint={t("subscriptions.filterActiveHint")}
                archivedHint={t("subscriptions.filterArchivedHint")}
              />
              <CategoryFilter
                categories={categories}
                value={categoryIds}
                onChange={setCategoryIds}
                label={t("subscriptions.categoryFilter")}
              />
              <Select
                value={sort}
                onValueChange={(value) => {
                  setSort(value as Sort);
                  setPage(1);
                }}
              >
                <SelectTrigger className="w-44" aria-label={t("subscriptions.sortLabel")}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {SORTS.map((option) => (
                    <SelectItem key={option} value={option}>
                      {t(`subscriptions.sort.${option}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <ViewModeToggle value={view} onChange={setView} allowGantt />
            </div>
          </div>

      {/* List, cards or Gantt, depending on the remembered preference. */}
      {isPending ? (
        view === "gantt" ? (
          <div className="flex flex-col gap-2 rounded-lg border p-4">
            <Skeleton className="h-8 w-full" />
            {Array.from({ length: 5 }).map((_, i) => (
              <Skeleton key={i} className="h-11 w-full" />
            ))}
          </div>
        ) : view === "cards" ? (
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {Array.from({ length: 6 }).map((_, i) => (
              <Skeleton key={i} className="h-44 rounded-xl" />
            ))}
          </div>
        ) : (
          <div className="overflow-hidden rounded-lg border">
            <TableSkeleton cols={7} />
          </div>
        )
      ) : isError ? (
        <div className="overflow-hidden rounded-lg border">
          <ErrorState
            message={String((error as { error?: { msg?: string } })?.error?.msg ?? error)}
            onRetry={() => void refetch()}
          />
        </div>
      ) : subs.length === 0 ? (
        <div className="overflow-hidden rounded-lg border">
          <EmptyState
            icon={<CreditCardIcon />}
            title={
              debouncedSearch || categoryIds.length > 0
                ? t("subscriptions.noMatches")
                : archivedOnly
                  ? t("subscriptions.emptyArchived")
                  : t("subscriptions.empty")
            }
            bordered={false}
            action={
              archivedOnly || debouncedSearch || categoryIds.length > 0 ? undefined : (
                <Button variant="outline" size="sm" onClick={() => setCreateOpen(true)}>
                  {t("subscriptions.new")}
                </Button>
              )
            }
          />
        </div>
      ) : view === "cards" ? (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {subs.map((s) => {
            const nextAt = nextRenewalDate(s);
            const prepaid = hasPrepaidCoverage(s);
            return (
              <Card
                key={s.id}
                data-testid="subscription-card"
                className="cursor-pointer gap-3 px-4 py-4 transition-colors"
                onClick={() => setDetailId(s.id)}
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-2.5">
                    <EntityIcon
                      src={s.logo_url}
                      categoryIcon={categoryIconById.get(s.category_id ?? "")}
                      className="bg-muted size-10"
                    />
                    <div className="min-w-0">
                      <p className="truncate text-sm font-medium">{s.name}</p>
                      <TagBadges tags={s.tags} className="mt-1" />
                    </div>
                  </div>
                  <SubscriptionStatusBadge status={s.status} />
                </div>

                <div className="flex items-end justify-between gap-2">
                  <div className="flex flex-col">
                    <span className="flex flex-wrap items-baseline gap-1.5">
                      <MoneyDisplay
                        amount={s.amount}
                        currency={s.currency}
                        className="text-base font-semibold tabular-nums"
                      />
                      <BillingCycleBadge
                        interval={s.billing_interval}
                        unit={s.billing_unit}
                        permanent={s.permanent}
                      />
                    </span>
                  </div>
                  <div className="flex flex-col text-right">
                    <span className="text-muted-foreground text-xs">
                      {s.auto_renew
                        ? t("subscriptions.columns.nextBilling")
                        : t("subscriptionDetail.nextRenewal")}
                    </span>
                    {nextAt ? (
                      <span className="text-sm">
                        <DateFormat date={nextAt} />
                      </span>
                    ) : (
                      <span className="text-sm">{t("subscriptions.none")}</span>
                    )}
                    {prepaid && s.current_period_end ? (
                      <span className="text-muted-foreground text-xs">
                        {t("subscriptions.currentPeriodUntil")}{" "}
                        <DateFormat date={s.current_period_end} />
                      </span>
                    ) : null}
                  </div>
                </div>

                <div className="text-muted-foreground flex flex-wrap items-center justify-between gap-2 text-xs">
                  <span className="min-w-0 truncate">
                    {s.category_id
                      ? (categoryLabel(categories, s.category_id) ?? t("subscriptions.none"))
                      : t("subscriptions.none")}
                  </span>
                  {s.auto_renew ? <AutoRenewBadge /> : <ManualRenewBadge />}
                </div>

                {s.cancel_at_period_end ? (
                  <div className="text-xs text-amber-600 dark:text-amber-400">
                    {t("subscriptions.cancelsAtPeriodEnd")}
                  </div>
                ) : null}

                <div className="border-t pt-2">{actionsFor(s)}</div>
              </Card>
            );
          })}
        </div>
      ) : view === "gantt" ? (
        <SubscriptionGantt subscriptions={subs} onSelect={setDetailId} />
      ) : (
        <div className="overflow-hidden rounded-lg border">
          <Table>
            <TableHeader>
              <TableRow data-head="true">
                <TableStickyCell corner="tl">
                  {t("subscriptions.columns.service")}
                </TableStickyCell>
                <TableHead>{t("subscriptions.columns.category")}</TableHead>
                <TableHead>{t("subscriptions.columns.cycle")}</TableHead>
                <TableHead className="text-right">{t("subscriptions.columns.amount")}</TableHead>
                <TableHead>{t("subscriptions.columns.nextBilling")}</TableHead>
                <TableHead>{t("subscriptions.columns.status")}</TableHead>
                <TableActionCell corner="tr">
                  {t("subscriptions.columns.actions")}
                </TableActionCell>
              </TableRow>
            </TableHeader>
            <TableBody>
              {subs.map((s, i) => (
                <TableRow
                  key={s.id}
                  className="cursor-pointer"
                  onClick={() => setDetailId(s.id)}
                >
                  <TableStickyCell corner={i === subs.length - 1 ? "bl" : undefined}>
                    <span className="flex items-center gap-2">
                      <EntityIcon
                        src={s.logo_url}
                        categoryIcon={categoryIconById.get(s.category_id ?? "")}
                        className="size-5"
                      />
                      <span>{s.name}</span>
                      {s.cancel_at_period_end && (
                        <span className="text-amber-600 dark:text-amber-400 text-xs">
                          {t("subscriptions.cancelsAtPeriodEnd")}
                        </span>
                      )}
                    </span>
                  </TableStickyCell>
                  <TableCell>
                    <div className="flex flex-col items-start gap-1">
                      <span>
                        {s.category_id
                          ? (categoryLabel(categories, s.category_id) ?? "—")
                          : t("subscriptions.none")}
                      </span>
                      <TagBadges tags={s.tags} />
                    </div>
                  </TableCell>
                  <TableCell>
                    <BillingCycleBadge
                      interval={s.billing_interval}
                      unit={s.billing_unit}
                      permanent={s.permanent}
                    />
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    <MoneyDisplay amount={s.amount} currency={s.currency} />
                  </TableCell>
                  <TableCell>
                    {nextRenewalDate(s) ? (
                      <div className="flex flex-col items-start gap-0.5">
                        <span className="flex items-center gap-1.5">
                          <DateFormat date={nextRenewalDate(s)!} />
                          {s.auto_renew ? <AutoRenewBadge /> : <ManualRenewBadge />}
                        </span>
                        {hasPrepaidCoverage(s) && s.current_period_end ? (
                          <span className="text-muted-foreground text-xs">
                            {t("subscriptions.currentPeriodUntil")}{" "}
                            <DateFormat date={s.current_period_end} />
                          </span>
                        ) : null}
                      </div>
                    ) : (
                      t("subscriptions.none")
                    )}
                  </TableCell>
                  <TableCell>
                    <SubscriptionStatusBadge status={s.status} />
                  </TableCell>
                  <TableActionCell corner={i === subs.length - 1 ? "br" : undefined}>
                    {actionsFor(s)}
                  </TableActionCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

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

      {/* Edit subscription: same shared form, seeded from the row. */}
      <Dialog open={!!editTarget} onOpenChange={(open) => !open && setEditTarget(null)}>
        <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{t("subscriptionForm.editTitle")}</DialogTitle>
            <DialogDescription>{editTarget?.name}</DialogDescription>
          </DialogHeader>
          <SubscriptionForm
            initial={editTarget ?? undefined}
            submitting={update.isPending}
            submitLabel={t("common.save")}
            cancelLabel={t("common.cancel")}
            onSubmit={(values) => editTarget && update.mutate({ id: editTarget.id, form: values })}
            onCancel={() => setEditTarget(null)}
          />
        </DialogContent>
      </Dialog>

      {/* Create subscription as a dialog (shared SubscriptionForm). */}
      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{t("subscriptionForm.title")}</DialogTitle>
            <DialogDescription>{t("subscriptionForm.subtitle")}</DialogDescription>
          </DialogHeader>
          <SubscriptionForm
            submitting={create.isPending}
            submitLabel={t("subscriptionForm.create")}
            cancelLabel={t("common.cancel")}
            onSubmit={(values) => create.mutate(values)}
            onCancel={() => setCreateOpen(false)}
          />
        </DialogContent>
      </Dialog>

      {/* Row click opens details in a drawer without touching the URL. */}
      <SubscriptionDetailDialog
        subscriptionId={detailId}
        onOpenChange={(open) => {
          if (!open) setDetailId(null);
        }}
      />

      <ConfirmDialog
        open={!!deleteTarget}
        onOpenChange={(open) => !open && setDeleteTarget(null)}
        title={t("common.confirmDelete", { name: deleteTarget?.name ?? "" })}
        description={t("subscriptions.deleteHint")}
        confirmLabel={t("subscriptions.delete")}
        destructive
        onConfirm={() => deleteTarget && remove.mutate(deleteTarget.id)}
      />

      <ConfirmDialog
        open={!!archiveTarget}
        onOpenChange={(open) => !open && setArchiveTarget(null)}
        title={t("common.confirmArchive", { name: archiveTarget?.name ?? "" })}
        description={t("subscriptionDetail.archiveHint")}
        confirmLabel={t("subscriptions.archive")}
        onConfirm={() => {
          if (archiveTarget) {
            archive.mutate(archiveTarget.id);
            setArchiveTarget(null);
          }
        }}
      />
    </div>
  );
}

export const Component = SubscriptionPage;
