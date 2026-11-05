import { format } from "date-fns";
import { useNavigate } from "react-router";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import { api, errorText } from "@/lib/api-client";
import { PageHeader } from "@/components/layout/PageHeader";
import { Card, CardContent } from "@/components/ui/card";
import { SubscriptionForm, type SubscriptionFormValues } from "./SubscriptionForm";

export function SubscriptionNewPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const queryClient = useQueryClient();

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
      void navigate("/subscriptions");
    },
    onError: (err) => toast.error(errorText(err)),
  });

  return (
    <div className="mx-auto flex max-w-xl flex-col gap-6">
      <PageHeader
        title={t("subscriptionForm.title")}
        description={t("subscriptionForm.subtitle")}
      />

      <Card>
        <CardContent>
          <SubscriptionForm
            submitting={create.isPending}
            submitLabel={t("subscriptionForm.create")}
            cancelLabel={t("common.cancel")}
            onSubmit={(values) =>
              create.mutate({
                ...values,
                start_date: values.start_date || format(new Date(), "yyyy-MM-dd"),
              })
            }
            onCancel={() => void navigate("/subscriptions")}
          />
        </CardContent>
      </Card>
    </div>
  );
}

export const Component = SubscriptionNewPage;
