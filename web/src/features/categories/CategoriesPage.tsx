import { useEffect, useMemo, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { PencilIcon, PlusIcon, TagsIcon, TrashIcon } from "lucide-react";

import { api, errorText, type Category } from "@/lib/api-client";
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

// ---------- create/edit dialog ----------

function CategoryDialog({
  open,
  editing,
  onOpenChange,
  onSaved,
}: {
  open: boolean;
  /** null = create mode. */
  editing: Category | null;
  onOpenChange: (open: boolean) => void;
  onSaved: () => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();

  const schema = useMemo(
    () =>
      z.object({
        name: z.string().min(1, t("errors.required")),
        icon: z.string().optional(),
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
    if (open) reset(editing ? { name: editing.name, icon: editing.icon || undefined } : {});
  }, [open, editing, reset]);

  const save = useMutation({
    mutationFn: async (values: { name: string; icon?: string }) => {
      const body = { name: values.name, ...(values.icon ? { icon: values.icon } : {}) };
      if (editing) {
        const { error } = await api.PATCH("/categories/{id}", {
          params: { path: { id: editing.id } },
          body,
        });
        if (error) throw error;
        return;
      }
      const { error } = await api.POST("/categories", { body });
      if (error) throw error;
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["categories"] });
      onSaved();
      toast.success(editing ? t("toast.categorySaved") : t("toast.categoryCreated"));
      onOpenChange(false);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>
            {editing ? t("categories.editTitle") : t("categories.newTitle")}
          </DialogTitle>
          <DialogDescription>{t("categories.dialogDesc")}</DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => void handleSubmit((v) => save.mutate(v))(e)}
        >
          <div className="flex flex-col gap-2">
            <Label htmlFor="cat-name">{t("categories.name")}</Label>
            <Input
              id="cat-name"
              placeholder={t("categories.namePlaceholder")}
              aria-invalid={!!errors.name}
              {...register("name")}
            />
            {errors.name && <p className="text-destructive text-sm">{errors.name.message}</p>}
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="cat-icon">{t("categories.icon")}</Label>
            <Input id="cat-icon" placeholder="code" {...register("icon")} />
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

export function CategoriesPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [dialog, setDialog] = useState<{ open: boolean; editing: Category | null }>({
    open: false,
    editing: null,
  });

  const { data, isPending, isError, error, refetch, isFetching } = useQuery({
    queryKey: ["categories"],
    queryFn: async () => {
      const { data, error } = await api.GET("/categories");
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });

  const remove = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/categories/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["categories"] });
      void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
      toast.success(t("toast.categoryRemoved"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const categories = data?.categories ?? [];

  return (
    <div className="flex flex-col gap-4">
      <PageHeader
        title={t("categories.title")}
        description={categories.length > 0 ? t("common.total", { count: categories.length }) : undefined}
        actions={
          <>
            <RefreshButton onClick={() => void refetch()} fetching={isFetching} />
            <Button
              size="sm"
              onClick={() => setDialog({ open: true, editing: null })}
            >
              <PlusIcon />
              {t("categories.new")}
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
        ) : categories.length === 0 ? (
          <EmptyState
            icon={<TagsIcon />}
            title={t("categories.empty")}
            bordered={false}
            action={
              <Button
                variant="outline"
                size="sm"
                onClick={() => setDialog({ open: true, editing: null })}
              >
                {t("categories.new")}
              </Button>
            }
          />
        ) : (
          <Table>
            <TableHeader>
              <TableRow data-head="true">
                <TableStickyCell className="font-medium" corner="tl">
                  {t("categories.name")}
                </TableStickyCell>
                <TableHead>{t("categories.icon")}</TableHead>
                <TableActionCell corner="tr">{t("categories.actions")}</TableActionCell>
              </TableRow>
            </TableHeader>
            <TableBody>
              {categories.map((c, i) => (
                <TableRow key={c.id}>
                  <TableStickyCell corner={i === categories.length - 1 ? "bl" : undefined}>
                    <span className="font-medium">{c.name}</span>
                  </TableStickyCell>
                  <TableCell className="text-muted-foreground">{c.icon || "—"}</TableCell>
                  <TableActionCell corner={i === categories.length - 1 ? "br" : undefined}>
                    <div className="flex justify-end gap-1">
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label={t("categories.edit")}
                        title={t("categories.edit")}
                        onClick={() => setDialog({ open: true, editing: c })}
                      >
                        <PencilIcon className="size-4" />
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        disabled={remove.isPending}
                        aria-label={t("common.delete")}
                        onClick={() => remove.mutate(c.id)}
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

      <CategoryDialog
        open={dialog.open}
        editing={dialog.editing}
        onOpenChange={(open) => !open && setDialog({ open: false, editing: null })}
        onSaved={() => void refetch()}
      />
    </div>
  );
}

export const Component = CategoriesPage;
