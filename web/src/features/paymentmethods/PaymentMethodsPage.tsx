import { useEffect, useMemo, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { PencilIcon, PlusIcon, TrashIcon, WalletIcon } from "lucide-react";

import { api, errorText, type PaymentMethod } from "@/lib/api-client";
import { ErrorState } from "@/components/feedback/ErrorState";
import { EmptyState } from "@/components/feedback/EmptyState";
import { RefreshButton } from "@/components/feedback/RefreshButton";
import { PageHeader } from "@/components/layout/PageHeader";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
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

// ---------- create/edit dialog ----------

function MethodDialog({
  open,
  editing,
  onOpenChange,
}: {
  open: boolean;
  /** null = create mode. */
  editing: PaymentMethod | null;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();

  const schema = useMemo(
    () =>
      z.object({
        name: z.string().min(1, t("errors.required")),
        description: z.string().optional(),
      }),
    [t],
  );

  const {
    register,
    handleSubmit,
    reset,
    formState: { errors },
  } = useForm<z.infer<typeof schema>>({ resolver: zodResolver(schema) });

  // Seed the form each time the dialog opens.
  useEffect(() => {
    if (open) {
      reset(
        editing
          ? { name: editing.name, description: editing.description || undefined }
          : {},
      );
    }
  }, [open, editing, reset]);

  const save = useMutation({
    mutationFn: async (values: { name: string; description?: string }) => {
      const body = {
        name: values.name,
        ...(values.description ? { description: values.description } : {}),
      };
      if (editing) {
        const { error } = await api.PATCH("/payment-methods/{id}", {
          params: { path: { id: editing.id } },
          body,
        });
        if (error) throw error;
        return;
      }
      const { error } = await api.POST("/payment-methods", { body });
      if (error) throw error;
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["payment-methods"] });
      toast.success(editing ? t("toast.methodSaved") : t("toast.methodCreated"));
      onOpenChange(false);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>
            {editing ? t("paymentMethods.editTitle") : t("paymentMethods.newTitle")}
          </DialogTitle>
          <DialogDescription>{t("paymentMethods.dialogDesc")}</DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => void handleSubmit((v) => save.mutate(v))(e)}
        >
          <div className="flex flex-col gap-2">
            <Label htmlFor="pm-name">{t("paymentMethods.name")}</Label>
            <Input
              id="pm-name"
              placeholder={t("paymentMethods.namePlaceholder")}
              aria-invalid={!!errors.name}
              {...register("name")}
            />
            {errors.name && <p className="text-destructive text-sm">{errors.name.message}</p>}
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="pm-desc">{t("paymentMethods.description")}</Label>
            <Input
              id="pm-desc"
              placeholder={t("paymentMethods.descriptionPlaceholder")}
              {...register("description")}
            />
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" disabled={save.isPending}>
              {t("common.save")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

// ---------- page ----------

export function PaymentMethodsPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [dialog, setDialog] = useState<{ open: boolean; editing: PaymentMethod | null }>({
    open: false,
    editing: null,
  });

  const { data, isPending, isError, error, refetch, isFetching } = useQuery({
    queryKey: ["payment-methods"],
    queryFn: async () => {
      const { data, error } = await api.GET("/payment-methods");
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });

  const remove = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/payment-methods/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["payment-methods"] });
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
        description={
          methods.length > 0 ? t("common.total", { count: methods.length }) : undefined
        }
        actions={
          <>
            <RefreshButton onClick={() => void refetch()} fetching={isFetching} />
            <Button size="sm" onClick={() => setDialog({ open: true, editing: null })}>
              <PlusIcon />
              {t("paymentMethods.new")}
            </Button>
          </>
        }
      />

      {/* Four mutually exclusive states in one bordered container. */}
      <div className="overflow-hidden rounded-lg border">
        {isPending ? (
          <TableSkeleton cols={3} />
        ) : isError ? (
          <ErrorState
            message={String((error as { error?: { msg?: string } })?.error?.msg ?? error)}
            onRetry={() => void refetch()}
          />
        ) : methods.length === 0 ? (
          <EmptyState
            icon={<WalletIcon />}
            title={t("paymentMethods.empty")}
            bordered={false}
            action={
              <Button
                variant="outline"
                size="sm"
                onClick={() => setDialog({ open: true, editing: null })}
              >
                {t("paymentMethods.new")}
              </Button>
            }
          />
        ) : (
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
              {methods.map((m, i) => (
                <TableRow key={m.id}>
                  <TableStickyCell corner={i === methods.length - 1 ? "bl" : undefined}>
                    <span className="font-medium">{m.name}</span>
                  </TableStickyCell>
                  <TableCell className="text-muted-foreground">
                    {m.description || "—"}
                  </TableCell>
                  <TableActionCell corner={i === methods.length - 1 ? "br" : undefined}>
                    <div className="flex justify-end gap-1">
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label={t("paymentMethods.edit")}
                        title={t("paymentMethods.edit")}
                        onClick={() => setDialog({ open: true, editing: m })}
                      >
                        <PencilIcon className="size-4" />
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        disabled={remove.isPending}
                        aria-label={t("common.delete")}
                        onClick={() => remove.mutate(m.id)}
                      >
                        <TrashIcon className="size-4 hover:text-destructive" />
                      </Button>
                    </div>
                  </TableActionCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </div>

      <MethodDialog
        open={dialog.open}
        editing={dialog.editing}
        onOpenChange={(open) => !open && setDialog({ open: false, editing: null })}
      />
    </div>
  );
}

export const Component = PaymentMethodsPage;
