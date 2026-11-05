import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { PlusIcon, TrashIcon, WalletIcon } from "lucide-react";

import { api, errorText, type PaymentMethod } from "@/lib/api-client";
import { ErrorState } from "@/components/feedback/ErrorState";
import { EmptyState } from "@/components/feedback/EmptyState";
import { RefreshButton } from "@/components/feedback/RefreshButton";
import { PageHeader } from "@/components/layout/PageHeader";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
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
import { TableSkeleton } from "@/components/data-display/TableSkeleton";

// Payment methods are display metadata only — never card numbers or
// other payment credentials (plan §4.6).
export function PaymentMethodsPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();

  const { data, isPending, isError, error, refetch, isFetching } = useQuery({
    queryKey: ["payment-methods"],
    queryFn: async () => {
      const { data, error } = await api.GET("/payment-methods");
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ["payment-methods"] });

  const create = useMutation({
    mutationFn: async (body: { name: string; description?: string }) => {
      const { error } = await api.POST("/payment-methods", { body });
      if (error) throw error;
    },
    onSuccess: () => {
      invalidate();
      toast.success(t("toast.methodCreated"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const rename = useMutation({
    mutationFn: async (m: { id: string; name: string; description?: string }) => {
      const { error } = await api.PATCH("/payment-methods/{id}", {
        params: { path: { id: m.id } },
        body: { name: m.name, description: m.description },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      invalidate();
      toast.success(t("toast.methodSaved"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const remove = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/payment-methods/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      invalidate();
      void queryClient.invalidateQueries({ queryKey: ["payments"] });
      toast.success(t("toast.methodRemoved"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const methods = data?.payment_methods ?? [];

  return (
    <div className="flex flex-col gap-4">
      <PageHeader
        title={t("paymentMethods.title")}
        description={t("common.total", { count: methods.length })}
        actions={<RefreshButton onClick={() => void refetch()} fetching={isFetching} />}
      />

      <div className="overflow-hidden rounded-lg border">
        {isPending ? (
          <TableSkeleton cols={3} />
        ) : isError ? (
          <ErrorState
            message={String((error as { error?: { msg?: string } })?.error?.msg ?? error)}
            onRetry={() => void refetch()}
          />
        ) : methods.length === 0 ? (
          <EmptyState icon={<WalletIcon />} title={t("paymentMethods.empty")} bordered={false} />
        ) : (
          <MethodTable
            rows={methods}
            saving={create.isPending || rename.isPending || remove.isPending}
            onRename={(id, name, description) => rename.mutate({ id, name, description })}
            onRemove={(id) => remove.mutate(id)}
          />
        )}
      </div>

      <AddMethodRow disabled={create.isPending} onAdd={(body) => create.mutate(body)} />
    </div>
  );
}

function MethodTable({
  rows,
  saving,
  onRename,
  onRemove,
}: {
  rows: PaymentMethod[];
  saving: boolean;
  onRename: (id: string, name: string, description?: string) => void;
  onRemove: (id: string) => void;
}) {
  const { t } = useTranslation();
  const [nameDrafts, setNameDrafts] = useState<Record<string, string>>({});
  const [descDrafts, setDescDrafts] = useState<Record<string, string>>({});

  return (
    <Table>
      <TableHeader>
        <TableRow data-head="true">
          <TableStickyCell className="font-medium" corner="tl">
            {t("paymentMethods.name")}
          </TableStickyCell>
          <TableHead>{t("paymentMethods.description")}</TableHead>
          <TableActionCell corner="tr">{t("paymentMethods.actions")}</TableActionCell>
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((m, i) => {
          const nameDraft = nameDrafts[m.id];
          const descDraft = descDrafts[m.id];
          const dirty =
            (nameDraft !== undefined && nameDraft !== m.name) ||
            (descDraft !== undefined && (descDraft ?? "") !== m.description);
          return (
            <TableRow key={m.id}>
              <TableStickyCell corner={i === rows.length - 1 ? "bl" : undefined}>
                <Input
                  className="h-8 w-44"
                  aria-label={t("paymentMethods.name")}
                  value={nameDraft ?? m.name}
                  onChange={(e) => setNameDrafts((d) => ({ ...d, [m.id]: e.target.value }))}
                />
              </TableStickyCell>
              <TableCell>
                <Input
                  className="h-8 w-56"
                  aria-label={t("paymentMethods.description")}
                  value={descDraft ?? m.description}
                  onChange={(e) => setDescDrafts((d) => ({ ...d, [m.id]: e.target.value }))}
                />
              </TableCell>
              <TableActionCell corner={i === rows.length - 1 ? "br" : undefined}>
                <div className="flex justify-end gap-1">
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={!dirty || saving}
                    onClick={() => onRename(m.id, nameDraft ?? m.name, descDraft ?? "")}
                  >
                    {t("common.save")}
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    disabled={saving}
                    aria-label={t("common.delete")}
                    onClick={() => onRemove(m.id)}
                  >
                    <TrashIcon className="size-4 hover:text-destructive" />
                  </Button>
                </div>
              </TableActionCell>
            </TableRow>
          );
        })}
      </TableBody>
    </Table>
  );
}

function AddMethodRow({
  disabled,
  onAdd,
}: {
  disabled: boolean;
  onAdd: (body: { name: string; description?: string }) => void;
}) {
  const { t } = useTranslation();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");

  return (
    <div className="flex flex-wrap items-end gap-2">
      <div className="flex w-44 flex-col gap-1.5">
        <Label>{t("paymentMethods.name")}</Label>
        <Input
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder={t("paymentMethods.namePlaceholder")}
        />
      </div>
      <div className="flex flex-1 flex-col gap-1.5">
        <Label>{t("paymentMethods.description")}</Label>
        <Input
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          placeholder={t("paymentMethods.descriptionPlaceholder")}
        />
      </div>
      <Button
        variant="outline"
        disabled={disabled || !name.trim()}
        onClick={() => {
          onAdd({ name: name.trim(), description: description.trim() || undefined });
          setName("");
          setDescription("");
        }}
      >
        <PlusIcon className="size-4" />
        {t("paymentMethods.add")}
      </Button>
    </div>
  );
}

export const Component = PaymentMethodsPage;
