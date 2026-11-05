import { useState } from "react";
import { useNavigate } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { CreditCardIcon, PencilIcon, PlusIcon, SearchIcon, TrashIcon } from "lucide-react";

import { api, errorText, type Subscription } from "@/lib/api-client";
import { usePagination } from "@/hooks/use-pagination";
import { BillingCycleBadge, DateFormat, MoneyDisplay } from "@/components/data-display/money";
import { SubscriptionStatusBadge } from "@/components/data-display/StatusBadge";
import { Pagination } from "@/components/data-display/Pagination";
import { TableSkeleton } from "@/components/data-display/TableSkeleton";
import { ConfirmDialog } from "@/components/feedback/ConfirmDialog";
import { EmptyState } from "@/components/feedback/EmptyState";
import { ErrorState } from "@/components/feedback/ErrorState";
import { RefreshButton } from "@/components/feedback/RefreshButton";
import { PageHeader } from "@/components/layout/PageHeader";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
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
import { SubscriptionForm, type SubscriptionFormValues } from "./SubscriptionForm";

export function SubscriptionsPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [search, setSearch] = useState("");
  const [createOpen, setCreateOpen] = useState(false);
  const [editTarget, setEditTarget] = useState<Subscription | null>(null);
  const [archiveTarget, setArchiveTarget] = useState<Subscription | null>(null);
  const queryClient = useQueryClient();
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

  const create = useMutation({
    mutationFn: async (values: SubscriptionFormValues) => {
      const body: Record<string, unknown> = {
        ...values,
        billing_interval: Number(values.billing_interval),
      };
      if (!values.trial_end) delete body.trial_end;
      if (!values.notes) delete body.notes;
      if (!values.website_url) delete body.website_url;
      if (!values.management_url) delete body.management_url;
      const { data, error } = await api.POST("/subscriptions", { body });
      if (error) throw error;
      return data;
    },
    onSuccess: () => {
      toast.success(t("toast.subscriptionCreated"));
      void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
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
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
      setEditTarget(null);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const archive = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/subscriptions/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
      toast.success(t("toast.archived"));
      setArchiveTarget(null);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  return (
    <div className="flex flex-col gap-4">
      <PageHeader
        title={t("subscriptions.title")}
        description={total > 0 ? t("common.total", { count: total }) : undefined}
        actions={
          <>
            <RefreshButton onClick={() => void refetch()} fetching={isFetching} />
            <Button size="sm" onClick={() => setCreateOpen(true)}>
              <PlusIcon />
              {t("subscriptions.new")}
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
          <TableSkeleton cols={6} />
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
              <Button variant="outline" size="sm" onClick={() => setCreateOpen(true)}>
                {t("subscriptions.new")}
              </Button>
            }
          />
        ) : (
          <Table>
            <TableHeader>
              <TableRow data-head="true">
                <TableStickyCell corner="tl">
                  {t("subscriptions.columns.service")}
                </TableStickyCell>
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
                  onClick={() => void navigate(`/subscriptions/${s.id}`)}
                >
                  <TableStickyCell corner={i === subs.length - 1 ? "bl" : undefined}>
                    <span>{s.name}</span>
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
                  <TableCell>
                    <SubscriptionStatusBadge status={s.status} />
                  </TableCell>
                  <TableActionCell corner={i === subs.length - 1 ? "br" : undefined}>
                    <div className="flex justify-end gap-1">
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label={t("subscriptions.edit")}
                        title={t("subscriptions.edit")}
                        onClick={(e) => {
                          e.stopPropagation();
                          setEditTarget(s);
                        }}
                      >
                        <PencilIcon className="size-4" />
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label={t("subscriptions.archive")}
                        title={t("subscriptions.archive")}
                        onClick={(e) => {
                          e.stopPropagation();
                          setArchiveTarget(s);
                        }}
                      >
                        <TrashIcon className="text-destructive size-4" />
                      </Button>
                    </div>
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

      {/* Edit subscription: same shared form, seeded from the row. */}
      <Dialog open={!!editTarget} onOpenChange={(open) => !open && setEditTarget(null)}>
        <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-xl">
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
      </Dialog>,

      {/* Create subscription as a dialog (shared SubscriptionForm). */}
      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-xl">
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

      <ConfirmDialog
        open={!!archiveTarget}
        onOpenChange={(open) => !open && setArchiveTarget(null)}
        title={t("common.confirmDelete", { name: archiveTarget?.name ?? "" })}
        description={t("subscriptionDetail.archiveHint")}
        confirmLabel={t("subscriptions.archive")}
        destructive
        onConfirm={() => archiveTarget && archive.mutate(archiveTarget.id)}
      />
    </div>
  );
}

export const Component = SubscriptionsPage;
