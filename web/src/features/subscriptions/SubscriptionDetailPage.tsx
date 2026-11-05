import { useState } from "react";
import { useNavigate, useParams } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { ArchiveIcon, ExternalLinkIcon, PencilIcon } from "lucide-react";

import { api, errorText } from "@/lib/api-client";
import { ConfirmDialog } from "@/components/feedback/ConfirmDialog";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  BillingCycleBadge,
  DateFormat,
  MoneyDisplay,
} from "@/components/data-display/money";
import { SubscriptionStatusBadge } from "@/components/data-display/StatusBadge";
import { PageHeader } from "@/components/layout/PageHeader";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Separator } from "@/components/ui/separator";
import { Skeleton } from "@/components/ui/skeleton";
import { SubscriptionForm, type SubscriptionFormValues } from "./SubscriptionForm";

export function SubscriptionDetailPage() {
  const { t } = useTranslation();
  const { id } = useParams();
  // Route is /subscriptions/:id — id is always present here.
  const subId = id ?? "";
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [confirmArchive, setConfirmArchive] = useState(false);
  const [editOpen, setEditOpen] = useState(false);

  const { data, isLoading, isError } = useQuery({
    queryKey: ["subscriptions", id],
    queryFn: async () => {
      const { data, error } = await api.GET("/subscriptions/{id}", {
        params: { path: { id: subId } },
      });
      if (error) throw error;
      return data;
    },
  });

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
  };

  const transition = useMutation({
    mutationFn: async (action: "pause" | "resume" | "cancel" | "renew") => {
      const params = { params: { path: { id: subId } } };
      const call = {
        pause: () => api.POST("/subscriptions/{id}/pause", params),
        resume: () => api.POST("/subscriptions/{id}/resume", params),
        cancel: () => api.POST("/subscriptions/{id}/cancel", params),
        renew: () => api.POST("/subscriptions/{id}/renew", params),
      }[action];
      const { data, error } = await call();
      if (error) throw error;
      return data;
    },
    onSuccess: (_d, action) => {
      invalidate();
      toast.success(t(`toast.${action}`));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const update = useMutation({
    mutationFn: async (values: SubscriptionFormValues) => {
      const body: Record<string, unknown> = {
        ...values,
        billing_interval: Number(values.billing_interval),
      };
      const { data, error } = await api.PATCH("/subscriptions/{id}", {
        params: { path: { id: subId } },
        body,
      });
      if (error) throw error;
      return data;
    },
    onSuccess: () => {
      toast.success(t("toast.subscriptionSaved"));
      invalidate();
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
      setEditOpen(false);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const archive = useMutation({
    mutationFn: async () => {
      const { error } = await api.DELETE("/subscriptions/{id}", {
        params: { path: { id: subId } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      invalidate();
      toast.success(t("toast.archived"));
      void navigate("/subscriptions");
    },
    onError: (err) => toast.error(errorText(err)),
  });

  if (isLoading) {
    return (
      <div className="flex flex-col gap-6">
        <Skeleton className="h-9 w-64" />
        <Skeleton className="h-56 w-full" />
      </div>
    );
  }
  if (isError || !data?.subscription) {
    return <p className="text-muted-foreground text-sm">{t("common.notFound")}</p>;
  }

  const s = data.subscription;
  const live = s.status === "active" || s.status === "trial";

  const row = (label: string, value: React.ReactNode) => (
    <div className="flex justify-between gap-4 py-2.5 text-sm">
      <span className="text-muted-foreground">{label}</span>
      <span className="text-right">{value}</span>
    </div>
  );

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={
          <span className="flex flex-wrap items-center gap-3">
            {s.name}
            <SubscriptionStatusBadge status={s.status} />
            <BillingCycleBadge interval={s.billing_interval} unit={s.billing_unit} />
          </span>
        }
        description={s.description || undefined}
        actions={
          <div className="flex flex-wrap gap-2">
            <Button variant="outline" size="sm" onClick={() => setEditOpen(true)}>
              <PencilIcon aria-hidden />
              {t("subscriptionDetail.actions.edit")}
            </Button>
            {live && (
              <>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={transition.isPending}
                  onClick={() => transition.mutate("pause")}
                >
                  {t("subscriptionDetail.actions.pause")}
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={transition.isPending || s.cancel_at_period_end}
                  onClick={() => transition.mutate("cancel")}
                >
                  {s.cancel_at_period_end
                    ? t("subscriptionDetail.actions.cancelling")
                    : t("subscriptionDetail.actions.cancel")}
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={transition.isPending}
                  onClick={() => transition.mutate("renew")}
                >
                  {t("subscriptionDetail.actions.renew")}
                </Button>
              </>
            )}
            {s.status === "paused" && (
              <Button
                variant="outline"
                size="sm"
                disabled={transition.isPending}
                onClick={() => transition.mutate("resume")}
              >
                {t("subscriptionDetail.actions.resume")}
              </Button>
            )}
            <Button
              variant="destructive"
              size="sm"
              disabled={archive.isPending}
              onClick={() => setConfirmArchive(true)}
            >
              <ArchiveIcon aria-hidden />
              {t("subscriptionDetail.actions.archive")}
            </Button>
          </div>
        }
      />

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>{t("subscriptionDetail.billing")}</CardTitle>
            <CardDescription>{t("subscriptionDetail.billingDesc")}</CardDescription>
          </CardHeader>
          <CardContent className="divide-y divide-border">
            {row(
              t("subscriptionDetail.amount"),
              <MoneyDisplay amount={s.amount} currency={s.currency} className="font-medium tabular-nums" />,
            )}
            {row(t("subscriptionDetail.startDate"), <DateFormat date={s.start_date} />)}
            {row(
              t("subscriptionDetail.currentPeriod"),
              s.current_period_end ? (
                <>
                  <DateFormat date={s.current_period_start} /> → <DateFormat date={s.current_period_end} />
                </>
              ) : (
                "—"
              ),
            )}
            {row(
              t("subscriptionDetail.nextBilling"),
              s.next_billing_date ? <DateFormat date={s.next_billing_date} /> : "—",
            )}
            {row(t("subscriptionDetail.trialEnd"), s.trial_end ? <DateFormat date={s.trial_end} /> : "—")}
            {row(
              t("subscriptionDetail.autoRenew"),
              s.auto_renew
                ? s.cancel_at_period_end
                  ? t("subscriptionDetail.autoRenewUntilPeriodEnd")
                  : t("common.yes")
                : t("common.no"),
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>{t("subscriptionDetail.details")}</CardTitle>
          </CardHeader>
          <CardContent className="flex flex-col gap-3 text-sm">
            {s.notes && (
              <>
                <div>
                  <div className="text-muted-foreground mb-1 text-xs font-medium uppercase tracking-wide">
                    {t("subscriptionDetail.notes")}
                  </div>
                  <p>{s.notes}</p>
                </div>
                <Separator />
              </>
            )}
            <div className="flex flex-col gap-2">
              {s.website_url && (
                <a
                  href={s.website_url}
                  target="_blank"
                  rel="noreferrer"
                  className="text-primary flex items-center gap-1.5 text-sm underline-offset-4 hover:underline"
                >
                  <ExternalLinkIcon className="size-3.5" aria-hidden />
                  {t("subscriptionDetail.website")}
                </a>
              )}
              {s.management_url && (
                <a
                  href={s.management_url}
                  target="_blank"
                  rel="noreferrer"
                  className="text-primary flex items-center gap-1.5 text-sm underline-offset-4 hover:underline"
                >
                  <ExternalLinkIcon className="size-3.5" aria-hidden />
                  {t("subscriptionDetail.manage")}
                </a>
              )}
              {!s.website_url && !s.management_url && !s.notes && (
                <p className="text-muted-foreground">—</p>
              )}
            </div>
          </CardContent>
        </Card>
      </div>

      {/* Edit: dialog with the shared form (no page navigation). */}
      <Dialog open={editOpen} onOpenChange={setEditOpen}>
        <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{t("subscriptionForm.editTitle")}</DialogTitle>
            <DialogDescription>{s.name}</DialogDescription>
          </DialogHeader>
          <SubscriptionForm
            initial={s}
            submitting={update.isPending}
            submitLabel={t("common.save")}
            cancelLabel={t("common.cancel")}
            onSubmit={(values) => update.mutate(values)}
            onCancel={() => setEditOpen(false)}
          />
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={confirmArchive}
        onOpenChange={setConfirmArchive}
        title={t("common.confirmDelete", { name: s.name })}
        description={t("subscriptionDetail.archiveHint")}
        confirmLabel={t("subscriptionDetail.actions.archive")}
        destructive
        onConfirm={() => archive.mutate()}
      />
    </div>
  );
}

export const Component = SubscriptionDetailPage;
