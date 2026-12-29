import { useMemo, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import {
  PencilIcon,
  PlusIcon,
  RotateCcwIcon,
  Trash2Icon,
} from "lucide-react";

import {
  api,
  errorText,
  type Payment,
  type Subscription,
} from "@/lib/api-client";
import { DateFormat, MoneyDisplay } from "@/components/data-display/money";
import { ConfirmDialog } from "@/components/feedback/ConfirmDialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { EditDialog, RefundDialog } from "./PaymentDialogs";

export type BillsSummary = {
  count: number;
  netPaid: string;
  lastPaidAt: string | null;
};

type BillGroup = {
  key: string;
  start?: string;
  end?: string;
  rows: Payment[];
};

/**
 * Full bill ledger for one subscription. Rows are grouped by billing
 * period, with bills that have no period collected in a final group.
 */
export function SubscriptionBillsPanel({
  subscription,
  payments,
  loading,
  summary,
  onAdd,
}: {
  subscription: Subscription;
  payments: Payment[];
  loading: boolean;
  summary: BillsSummary;
  onAdd: () => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [recordType, setRecordType] = useState<"all" | "charge" | "refund">("all");
  const [editTarget, setEditTarget] = useState<Payment | null>(null);
  const [refundTarget, setRefundTarget] = useState<Payment | null>(null);
  const [voidTarget, setVoidTarget] = useState<Payment | null>(null);

  const voidPayment = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/payments/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      toast.success(t("toast.paymentVoided"));
      void queryClient.invalidateQueries({ queryKey: ["payments"] });
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
      setVoidTarget(null);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const groups = useMemo(() => {
    const filtered = payments.filter(
      (payment) => recordType === "all" || payment.record_type === recordType,
    );
    const grouped = new Map<string, BillGroup>();
    for (const payment of filtered) {
      const hasPeriod = !!(payment.billing_period_start && payment.billing_period_end);
      const key = hasPeriod
        ? `${payment.billing_period_start}|${payment.billing_period_end}`
        : "__none__";
      let group = grouped.get(key);
      if (!group) {
        group = {
          key,
          start: payment.billing_period_start ?? undefined,
          end: payment.billing_period_end ?? undefined,
          rows: [],
        };
        grouped.set(key, group);
      }
      group.rows.push(payment);
    }

    const result = [...grouped.values()];
    for (const group of result) {
      group.rows.sort((a, b) => Date.parse(b.paid_at) - Date.parse(a.paid_at));
    }
    result.sort((a, b) => {
      if (!a.start && !b.start) return 0;
      if (!a.start) return 1;
      if (!b.start) return -1;
      return b.start.localeCompare(a.start);
    });
    return result;
  }, [payments, recordType]);

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Select
          value={recordType}
          onValueChange={(value) => setRecordType(value as typeof recordType)}
        >
          <SelectTrigger className="w-32" aria-label={t("payments.type")}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{t("payments.allTypes")}</SelectItem>
            <SelectItem value="charge">{t("payments.charge")}</SelectItem>
            <SelectItem value="refund">{t("payments.refund")}</SelectItem>
          </SelectContent>
        </Select>
        <Button size="sm" onClick={onAdd}>
          <PlusIcon aria-hidden />
          {t("payments.newCharge")}
        </Button>
      </div>

      {!loading ? (
        <div className="text-muted-foreground flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
          <span>{t("subscriptionDetail.paymentsSummary", { count: summary.count })}</span>
          <span aria-hidden>·</span>
          <span className="flex items-center gap-1">
            {t("subscriptionDetail.netSpent")}
            <MoneyDisplay
              amount={summary.netPaid}
              currency={subscription.currency}
              className="tabular-nums"
            />
          </span>
          {summary.lastPaidAt ? (
            <>
              <span aria-hidden>·</span>
              <span>
                {t("subscriptionDetail.lastPaid")} <DateFormat date={summary.lastPaidAt} />
              </span>
            </>
          ) : null}
        </div>
      ) : null}

      {loading ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-8 w-full" />
          <Skeleton className="h-20 w-full" />
          <Skeleton className="h-20 w-full" />
        </div>
      ) : payments.length === 0 ? (
        <p className="text-muted-foreground py-6 text-center text-sm">
          {t("subscriptionDetail.noPayments")}
        </p>
      ) : groups.length === 0 ? (
        <p className="text-muted-foreground py-6 text-center text-sm">
          {t("payments.noMatches")}
        </p>
      ) : (
        <div className="flex flex-col gap-4">
          {groups.map((group) => (
            <section key={group.key} className="rounded-md border">
              <div className="bg-muted/40 flex flex-wrap items-center justify-between gap-2 border-b px-3 py-2 text-xs">
                <span className="font-medium">
                  {group.start && group.end
                    ? `${group.start.slice(0, 10)} – ${group.end.slice(0, 10)}`
                    : t("subscriptionDetail.unassignedPeriod")}
                </span>
                <span className="text-muted-foreground">
                  {t("subscriptionDetail.paymentsSummary", { count: group.rows.length })}
                </span>
              </div>
              <div className="divide-y divide-border">
                {group.rows.map((payment) => {
                  const refund = payment.record_type === "refund";
                  return (
                    <div
                      key={payment.id}
                      className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
                    >
                      <div className="flex min-w-0 flex-wrap items-center gap-2 text-xs">
                        <Badge variant={refund ? "warning" : "success"}>
                          {t(`payments.${payment.record_type}`)}
                        </Badge>
                        {payment.billing_kind !== "cycle" ? (
                          <Badge
                            variant={
                              payment.billing_kind === "adjustment" ? "secondary" : "muted"
                            }
                          >
                            {t(`payments.billingKinds.${payment.billing_kind}`)}
                          </Badge>
                        ) : null}
                        <DateFormat date={payment.paid_at} />
                        {payment.billing_kind === "adjustment" &&
                        payment.service_period_start &&
                        payment.service_period_end ? (
                          <span className="text-muted-foreground">
                            {t("payments.servicePeriod")}:{" "}
                            {payment.service_period_start.slice(0, 10)} –{" "}
                            {payment.service_period_end.slice(0, 10)}
                          </span>
                        ) : null}
                        {payment.notes ? (
                          <span className="text-muted-foreground max-w-56 truncate">
                            {payment.notes}
                          </span>
                        ) : null}
                      </div>
                      <div className="ml-auto flex shrink-0 items-center gap-1">
                        <MoneyDisplay
                          amount={refund ? `-${payment.amount}` : payment.amount}
                          currency={payment.currency}
                          className="text-xs tabular-nums"
                        />
                        <Tooltip>
                          <TooltipTrigger asChild>
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              aria-label={t("payments.edit")}
                              onClick={() => setEditTarget(payment)}
                            >
                              <PencilIcon className="size-4" />
                            </Button>
                          </TooltipTrigger>
                          <TooltipContent>{t("payments.edit")}</TooltipContent>
                        </Tooltip>
                        {!refund && (
                          <Tooltip>
                            <TooltipTrigger asChild>
                              <Button
                                variant="ghost"
                                size="icon-sm"
                                aria-label={t("payments.newRefund")}
                                onClick={() => setRefundTarget(payment)}
                              >
                                <RotateCcwIcon className="size-4" />
                              </Button>
                            </TooltipTrigger>
                            <TooltipContent>{t("payments.newRefund")}</TooltipContent>
                          </Tooltip>
                        )}
                        <Tooltip>
                          <TooltipTrigger asChild>
                            <Button
                              variant="destructive-ghost"
                              size="icon-sm"
                              aria-label={t("payments.void")}
                              disabled={voidPayment.isPending}
                              onClick={() => setVoidTarget(payment)}
                            >
                              <Trash2Icon className="size-4" />
                            </Button>
                          </TooltipTrigger>
                          <TooltipContent>{t("payments.void")}</TooltipContent>
                        </Tooltip>
                      </div>
                    </div>
                  );
                })}
              </div>
            </section>
          ))}
        </div>
      )}

      <EditDialog
        payment={editTarget}
        subscription={subscription}
        payments={payments}
        onOpenChange={(open) => !open && setEditTarget(null)}
      />
      <RefundDialog
        charge={refundTarget}
        subscription={subscription}
        onOpenChange={(open) => !open && setRefundTarget(null)}
      />
      <ConfirmDialog
        open={!!voidTarget}
        onOpenChange={(open) => !open && setVoidTarget(null)}
        title={t("payments.voidConfirm", {
          amount: voidTarget?.amount ?? "",
          currency: voidTarget?.currency ?? "",
        })}
        description={t("payments.voidHint")}
        confirmLabel={t("payments.void")}
        destructive
        onConfirm={() => voidTarget && voidPayment.mutate(voidTarget.id)}
      />
    </div>
  );
}
