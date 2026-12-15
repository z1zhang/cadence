import { useEffect, useMemo, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { toast } from "sonner";
import { PencilIcon, PlusIcon, TagsIcon, Trash2Icon } from "lucide-react";

import { api, errorText, type Category } from "@/lib/api-client";
import { useCategories, categoryTree, type CategoryScope } from "@/hooks/use-categories";
import { CategoryIcon, CATEGORY_ICONS } from "@/components/data-display/CategoryIcon";
import { ConfirmDialog } from "@/components/feedback/ConfirmDialog";
import { ErrorState } from "@/components/feedback/ErrorState";
import { EmptyState } from "@/components/feedback/EmptyState";
import { RefreshButton } from "@/components/feedback/RefreshButton";
import { PageHeader } from "@/components/layout/PageHeader";
import { Button } from "@/components/ui/button";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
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
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";

// ---------- create/edit dialog ----------

function CategoryDialog({
  open,
  editing,
  categories,
  scope,
  onOpenChange,
  onSaved,
}: {
  open: boolean;
  /** null = create mode. */
  editing: Category | null;
  categories: Category[];
  /** Which list a NEW category belongs to (existing ones keep theirs). */
  scope: CategoryScope;
  onOpenChange: (open: boolean) => void;
  onSaved: () => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  // "" means top level; Radix Select forbids an empty item value, so the
  // root option travels as this sentinel.
  const NO_PARENT = "__root__";
  const [parent, setParent] = useState("");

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
    setValue,
    watch,
    formState: { errors },
  } = useForm<z.infer<typeof schema>>({ resolver: zodResolver(schema) });

  const icon = watch("icon") ?? "";
  const [iconOpen, setIconOpen] = useState(false);

  // Seed the form each time the dialog opens.
  useEffect(() => {
    if (!open) return;
    reset(editing ? { name: editing.name, icon: editing.icon || undefined } : {});
    setParent(editing?.parent_id ?? "");
  }, [open, editing, reset]);

  // A category that already has children cannot move under another
  // category: that would create a third level.
  const hasChildren = !!editing && categories.some((c) => c.parent_id === editing.id);
  const parentOptions = categories.filter(
    (c) => !c.parent_id && c.id !== editing?.id,
  );

  const save = useMutation({
    mutationFn: async (values: { name: string; icon?: string }) => {
      const body = {
        name: values.name,
        ...(values.icon ? { icon: values.icon } : {}),
        ...(!editing ? { scope } : {}),
        ...(scope === "subscription" ? { parent_id: parent } : {}),
      };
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
        </DialogHeader>
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => void handleSubmit((v) => save.mutate(v))(e)}
        >
          <div className="flex flex-col gap-2">
            <Label>{t("categories.icon")}</Label>
            <Popover open={iconOpen} onOpenChange={setIconOpen}>
              <PopoverTrigger asChild>
                <Button
                  type="button"
                  variant="outline"
                  className="justify-start gap-2"
                  aria-label={t("categories.chooseIcon")}
                >
                  <CategoryIcon name={icon} className="size-4" />
                  <span className="text-sm">
                    {icon || t("categories.chooseIcon")}
                  </span>
                </Button>
              </PopoverTrigger>
              <PopoverContent className="w-72 p-2" align="start">
                <div className="grid grid-cols-8 gap-1">
                  {CATEGORY_ICONS.map(({ name, Icon }) => (
                    <button
                      key={name}
                      type="button"
                      title={name}
                      aria-label={name}
                      aria-pressed={name === icon}
                      className={
                        "hover:bg-accent flex size-8 items-center justify-center rounded-md " +
                        (name === icon ? "bg-accent ring-ring ring-1" : "")
                      }
                      onClick={() => {
                        setValue("icon", name, { shouldDirty: true });
                        setIconOpen(false);
                      }}
                    >
                      <Icon className="size-4" />
                    </button>
                  ))}
                </div>
              </PopoverContent>
            </Popover>
          </div>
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
          {scope === "subscription" ? (
          <div className="flex flex-col gap-2">
            <Label>{t("categories.parent")}</Label>
            <Select
              value={parent || NO_PARENT}
              onValueChange={(v) => setParent(v === NO_PARENT ? "" : v)}
              disabled={hasChildren}
            >
              <SelectTrigger aria-label={t("categories.parent")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NO_PARENT}>{t("categories.noParent")}</SelectItem>
                {parentOptions.map((c) => (
                  <SelectItem key={c.id} value={c.id}>
                    {c.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {hasChildren ? (
              <p className="text-muted-foreground text-xs">{t("categories.hasChildrenHint")}</p>
            ) : null}
          </div>
          ) : null}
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
  const [deleteTarget, setDeleteTarget] = useState<Category | null>(null);
  // One page, two lists: subscription categories (two-level tree) and
  // equipment categories (flat). Same table, scope column.
  const [scope, setScope] = useState<CategoryScope>("subscription");

  const { data, isPending, isError, error, refetch, isFetching } = useCategories(scope);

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
      setDeleteTarget(null);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const categories = data ?? [];
  const tree = useMemo(() => categoryTree(categories), [categories]);
  // Flatten the two-level tree for the table; parents show their own plus
  // their children's subscription counts.
  const rows = useMemo(
    () =>
      tree.flatMap((parent) => [
        {
          cat: parent,
          depth: 0,
          childCount: parent.children.length,
          count:
            parent.item_count + parent.children.reduce((n, c) => n + c.item_count, 0),
        },
        ...parent.children.map((child) => ({
          cat: child,
          depth: 1,
          childCount: 0,
          count: child.item_count,
        })),
      ]),
    [tree],
  );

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

      <Tabs value={scope} onValueChange={(value) => setScope(value as CategoryScope)}>
        <TabsList>
          <TabsTrigger value="subscription">{t("categories.scope.subscription")}</TabsTrigger>
          <TabsTrigger value="equipment">{t("categories.scope.equipment")}</TabsTrigger>
        </TabsList>
      </Tabs>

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
                <TableStickyCell corner="tl">
                  {t("categories.name")}
                </TableStickyCell>
                <TableHead>
                  {scope === "subscription" ? t("categories.subscriptions") : t("categories.items")}
                </TableHead>
                <TableActionCell corner="tr">{t("categories.actions")}</TableActionCell>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row, i) => (
                <TableRow key={row.cat.id}>
                  <TableStickyCell corner={i === rows.length - 1 ? "bl" : undefined}>
                    {/* Children are shown by indentation + a lighter
                        treatment; no tree glyph. */}
                    <span
                      className={
                        row.depth === 1
                          ? "flex items-center gap-2 pl-7"
                          : "flex items-center gap-2"
                      }
                    >
                      <CategoryIcon
                        name={row.cat.icon}
                        className={
                          row.depth === 1
                            ? "text-muted-foreground/60 size-4 shrink-0"
                            : "text-muted-foreground size-4 shrink-0"
                        }
                      />
                      <span
                        className={
                          row.depth === 1 ? "text-muted-foreground" : "font-medium"
                        }
                      >
                        {row.cat.name}
                      </span>
                      {row.childCount > 0 ? (
                        <span className="text-muted-foreground text-xs">
                          {t("categories.childCount", { count: row.childCount })}
                        </span>
                      ) : null}
                    </span>
                  </TableStickyCell>
                  <TableCell className="tabular-nums">
                    {row.count > 0 ? (
                      <Link
                        to={
                          scope === "subscription"
                            ? `/subscriptions?category=${row.cat.id}`
                            : `/equipment?category=${row.cat.id}`
                        }
                        className="bg-muted text-foreground hover:bg-accent inline-flex h-6 min-w-6 items-center justify-center rounded-md px-1.5 text-xs font-medium tabular-nums transition-colors"
                        title={
                          scope === "subscription"
                            ? t("categories.viewSubscriptions", { name: row.cat.name })
                            : t("categories.viewEquipment", { name: row.cat.name })
                        }
                      >
                        {row.count}
                      </Link>
                    ) : (
                      <span className="bg-muted/60 text-muted-foreground inline-flex h-6 min-w-6 items-center justify-center rounded-md px-1.5 text-xs font-medium tabular-nums">
                        0
                      </span>
                    )}
                  </TableCell>
                  <TableActionCell corner={i === rows.length - 1 ? "br" : undefined}>
                    <div className="flex justify-end gap-1">
                      <Tooltip>
                        <TooltipTrigger asChild>
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            aria-label={t("categories.edit")}
                            onClick={() => setDialog({ open: true, editing: row.cat })}
                          >
                            <PencilIcon className="size-4" />
                          </Button>
                        </TooltipTrigger>
                        <TooltipContent>{t("categories.edit")}</TooltipContent>
                      </Tooltip>
                      <Tooltip>
                        <TooltipTrigger asChild>
                          <Button
                            variant="destructive-ghost"
                            size="icon-sm"
                            disabled={remove.isPending}
                            aria-label={t("common.delete")}
                            onClick={() => setDeleteTarget(row.cat)}
                          >
                            <Trash2Icon />
                          </Button>
                        </TooltipTrigger>
                        <TooltipContent>{t("common.delete")}</TooltipContent>
                      </Tooltip>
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
        categories={categories}
        scope={dialog.editing?.scope === "equipment" ? "equipment" : scope}
        onOpenChange={(open) => !open && setDialog({ open: false, editing: null })}
        onSaved={() => void refetch()}
      />

      <ConfirmDialog
        open={!!deleteTarget}
        onOpenChange={(open) => !open && setDeleteTarget(null)}
        title={t("common.confirmDelete", { name: deleteTarget?.name ?? "" })}
        description={t("categories.deleteHint")}
        confirmLabel={t("common.delete")}
        destructive
        onConfirm={() => deleteTarget && remove.mutate(deleteTarget.id)}
      />
    </div>
  );
}

export const Component = CategoriesPage;
