import { useNavigate, useParams } from "@tanstack/react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api, errorText } from "@/api/client";
import { Button, Card, CardHeader } from "@/components/ui";
import {
  BillingCycleBadge,
  DateFormat,
  MoneyDisplay,
  SubscriptionStatusBadge,
} from "@/components/money";

export function SubscriptionDetailPage() {
  const { id } = useParams({ from: "/app/subscriptions/$id" });
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  const { data, isLoading, isError, error } = useQuery({
    queryKey: ["subscriptions", id],
    queryFn: async () => {
      const { data, error } = await api.GET("/subscriptions/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
      return data;
    },
  });

  const transition = useMutation({
    mutationFn: async (action: "pause" | "resume" | "cancel" | "renew") => {
      const params = { params: { path: { id } } };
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
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
    },
  });

  const archive = useMutation({
    mutationFn: async () => {
      const { error } = await api.DELETE("/subscriptions/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
      void navigate({ to: "/subscriptions" });
    },
  });

  if (isLoading) return <p className="text-sm text-muted-foreground">Loading…</p>;
  if (isError) {
    return <p className="text-sm text-destructive">Failed to load: {String(error)}</p>;
  }
  if (!data?.subscription) {
    return <p className="text-sm text-muted-foreground">Subscription not found.</p>;
  }

  const s = data.subscription;
  const errText = transition.error ? errorText(transition.error) : null;

  const row = (label: string, value: React.ReactNode) => (
    <div className="flex justify-between gap-4 border-b border-border px-5 py-3 last:border-0">
      <span className="text-muted-foreground">{label}</span>
      <span className="text-right">{value}</span>
    </div>
  );

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <h1 className="text-xl font-semibold">{s.name}</h1>
          <SubscriptionStatusBadge status={s.status} />
          <BillingCycleBadge interval={s.billing_interval} unit={s.billing_unit} />
        </div>
        <div className="flex flex-wrap gap-2">
          {(s.status === "active" || s.status === "trial") && (
            <>
              <Button
                size="sm"
                variant="outline"
                disabled={transition.isPending}
                onClick={() => transition.mutate("pause")}
              >
                Pause
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={transition.isPending || s.cancel_at_period_end}
                onClick={() => transition.mutate("cancel")}
              >
                {s.cancel_at_period_end ? "Cancels at period end" : "Cancel"}
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={transition.isPending}
                onClick={() => transition.mutate("renew")}
              >
                Renew
              </Button>
            </>
          )}
          {s.status === "paused" && (
            <Button
              size="sm"
              variant="outline"
              disabled={transition.isPending}
              onClick={() => transition.mutate("resume")}
            >
              Resume
            </Button>
          )}
          <Button
            size="sm"
            variant="destructive"
            disabled={archive.isPending}
            onClick={() => {
              if (confirm(`Archive "${s.name}"?`)) archive.mutate();
            }}
          >
            Archive
          </Button>
        </div>
      </div>

      {errText && <p className="text-sm text-destructive">{errText}</p>}

      <Card>
        <CardHeader title="Billing" description="Amounts are exact decimals" />
        {row("Amount", <MoneyDisplay amount={s.amount} currency={s.currency} className="font-medium" />)}
        {row("Start date", <DateFormat date={s.start_date} />)}
        {row("Current period", s.current_period_end ? (
          <>
            <DateFormat date={s.current_period_start} /> → <DateFormat date={s.current_period_end} />
          </>
        ) : "—")}
        {row("Next billing", s.next_billing_date ? <DateFormat date={s.next_billing_date} /> : "—")}
        {row("Trial end", s.trial_end ? <DateFormat date={s.trial_end} /> : "—")}
        {row(
          "Auto renew",
          s.auto_renew ? (s.cancel_at_period_end ? "yes, until period end" : "yes") : "no",
        )}
      </Card>

      {(s.description || s.notes || s.website_url || s.management_url) && (
        <Card>
          <CardHeader title="Details" />
          {s.description && row("Description", s.description)}
          {s.notes && row("Notes", s.notes)}
          {s.website_url && (
            <div className="px-5 py-3">
              <a
                href={s.website_url}
                target="_blank"
                rel="noreferrer"
                className="text-sm underline underline-offset-4"
              >
                Website ↗
              </a>
            </div>
          )}
          {s.management_url && (
            <div className="px-5 py-3">
              <a
                href={s.management_url}
                target="_blank"
                rel="noreferrer"
                className="text-sm underline underline-offset-4"
              >
                Manage subscription ↗
              </a>
            </div>
          )}
        </Card>
      )}
    </div>
  );
}
