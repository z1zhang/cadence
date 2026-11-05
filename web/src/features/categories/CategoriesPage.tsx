import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { PlusIcon, TagsIcon, TrashIcon } from "lucide-react";

import { api, errorText, type Category } from "@/lib/api-client";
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

export function CategoriesPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();

  const { data, isPending, isError, error, refetch, isFetching } = useQuery({
    queryKey: ["categories"],
    queryFn: async () => {
      const { data, error } = await api.GET("/categories");
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ["categories"] });

  const create = useMutation({
    mutationFn: async (body: { name: string; icon?: string }) => {
      const { error } = await api.POST("/categories", { body });
      if (error) throw error;
    },
    onSuccess: () => {
      invalidate();
      toast.success(t("toast.categoryCreated"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const rename = useMutation({
    mutationFn: async (c: { id: string; name: string }) => {
      const { error } = await api.PATCH("/categories/{id}", {
        params: { path: { id: c.id } },
        body: { name: c.name },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      invalidate();
      toast.success(t("toast.categorySaved"));
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const remove = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/categories/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: () => {
      invalidate();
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
        description={t("common.total", { count: categories.length })}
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
        ) : categories.length === 0 ? (
          <EmptyState icon={<TagsIcon />} title={t("categories.empty")} bordered={false} />
        ) : (
          <CategoryTable
            rows={categories}
            saving={create.isPending || rename.isPending || remove.isPending}
            onRename={(id, name) => rename.mutate({ id, name })}
            onRemove={(id) => remove.mutate(id)}
          />
        )}
      </div>

      <AddCategoryRow
        disabled={create.isPending}
        onAdd={(body) => create.mutate(body)}
      />
    </div>
  );
}

function CategoryTable({
  rows,
  saving,
  onRename,
  onRemove,
}: {
  rows: Category[];
  saving: boolean;
  onRename: (id: string, name: string) => void;
  onRemove: (id: string) => void;
}) {
  const { t } = useTranslation();
  const [drafts, setDrafts] = useState<Record<string, string>>({});

  return (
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
        {rows.map((c, i) => {
          const draft = drafts[c.id];
          const dirty = draft !== undefined && draft !== c.name;
          return (
            <TableRow key={c.id}>
              <TableStickyCell corner={i === rows.length - 1 ? "bl" : undefined}>
                <Input
                  className="h-8 w-48"
                  aria-label={t("categories.name")}
                  value={draft ?? c.name}
                  onChange={(e) => setDrafts((d) => ({ ...d, [c.id]: e.target.value }))}
                />
              </TableStickyCell>
              <TableCell className="text-muted-foreground">{c.icon || "—"}</TableCell>
              <TableActionCell corner={i === rows.length - 1 ? "br" : undefined}>
                <div className="flex justify-end gap-1">
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={!dirty || saving}
                    onClick={() => onRename(c.id, draft)}
                  >
                    {t("common.save")}
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    disabled={saving}
                    aria-label={t("common.delete")}
                    onClick={() => onRemove(c.id)}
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

function AddCategoryRow({
  disabled,
  onAdd,
}: {
  disabled: boolean;
  onAdd: (body: { name: string; icon?: string }) => void;
}) {
  const { t } = useTranslation();
  const [name, setName] = useState("");
  const [icon, setIcon] = useState("");

  return (
    <div className="flex flex-wrap items-end gap-2">
      <div className="flex flex-1 flex-col gap-1.5">
        <Label>{t("categories.name")}</Label>
        <Input
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder={t("categories.namePlaceholder")}
        />
      </div>
      <div className="flex w-40 flex-col gap-1.5">
        <Label>{t("categories.icon")}</Label>
        <Input
          value={icon}
          onChange={(e) => setIcon(e.target.value)}
          placeholder="code"
        />
      </div>
      <Button
        variant="outline"
        disabled={disabled || !name.trim()}
        onClick={() => {
          void onAdd({ name: name.trim(), icon: icon.trim() || undefined });
          setName("");
          setIcon("");
        }}
      >
        <PlusIcon className="size-4" />
        {t("categories.add")}
      </Button>
    </div>
  );
}

export const Component = CategoriesPage;
