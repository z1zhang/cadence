import { useNavigate, useParams } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import { api, errorText } from "@/lib/api-client";
import { PageHeader } from "@/components/layout/PageHeader";
import { Card, CardContent } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { SubscriptionForm, type SubscriptionFormValues } from "./SubscriptionForm";

// PATCH semantics (nil = unchanged): we send every editable field, so
// clearing trial_end / notes / URLs transmits "" which the backend
// treats as "cleared".
export function SubscriptionEditPage() {
  const { t } = useTranslation();
  const { id } = useParams();
  const subId = id ?? "";
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  const { data, isLoading, isError } = useQuery({
    queryKey: ["subscriptions", subId],
    queryFn: async () => {
      const { data, error } = await api.GET("/subscriptions/{id}", {
        params: { path: { id: subId } },
      });
      if (error) throw error;
      return data;
    },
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
      void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
      void navigate(`/subscriptions/${subId}`);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  if (isLoading) {
    return (
      <div className="mx-auto flex max-w-xl flex-col gap-6">
        <Skeleton className="h-9 w-64" />
        <Skeleton className="h-96 w-full" />
      </div>
    );
  }
  if (isError || !data?.subscription) {
    return <p className="text-muted-foreground text-sm">{t("common.notFound")}</p>;
  }

  return (
    <div className="mx-auto flex max-w-xl flex-col gap-6">
      <PageHeader
        title={t("subscriptionForm.editTitle")}
        description={data.subscription.name}
      />

      <Card>
        <CardContent>
          <SubscriptionForm
            initial={data.subscription}
            submitting={update.isPending}
            submitLabel={t("common.save")}
            cancelLabel={t("common.cancel")}
            onSubmit={(values) => update.mutate(values)}
            onCancel={() => void navigate(`/subscriptions/${subId}`)}
          />
        </CardContent>
      </Card>
    </div>
  );
}

export const Component = SubscriptionEditPage;
