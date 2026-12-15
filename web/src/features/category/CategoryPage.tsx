import { useEffect, useMemo, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { toast } from "sonner";
import { PencilIcon, PlusIcon, TagsIcon, Trash2Icon } from "lucide-react";

import { api, errorText, type DictionaryItem } from "@/lib/api-client";
import {
  dictionaryTree,
  useDictionary,
  type DictionaryKind,
} from "@/hooks/use-dictionary";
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

const KINDS: DictionaryKind[] = [
  "subscription_category",
  "equipment_category",
  "brand",
  "purchase_channel",
  "equipment_bundle",
  "tag",
];

const countPillClass =
  "bg-muted inline-flex h-6 min-w-6 items-center justify-center rounded-md px-1.5 text-xs font-medium tabular-nums transition-colors";

function isCategoryKind(kind: DictionaryKind): boolean {
  return kind === "subscription_category" || kind === "equipment_category";
}

function deleteHintKey(kind: DictionaryKind): string {
  switch (kind) {
    case "subscription_category":
      return "categories.deleteHint";
    case "equipment_category":
      return "categories.deleteHintEquipment";
    case "brand":
      return "categories.deleteHintBrand";
    case "purchase_channel":
      return "categories.deleteHintPurchaseChannel";
    case "equipment_bundle":
      return "categories.deleteHintEquipmentBundle";
    case "tag":
      return "categories.deleteHintTag";
  }
}

// ---------- create/edit dialog ----------

function DictionaryDialog({
  open,
  editing,
  items,
  kind,
  onOpenChange,
  onSaved,
}: {
  open: boolean;
  /** null = create mode. */
  editing: DictionaryItem | null;
  items: DictionaryItem[];
  kind: DictionaryKind;
  onOpenChange: (open: boolean) => void;
  onSaved: () => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const categoryKind = isCategoryKind(kind);
  const kindLabel = t(`categories.kind.${kind}`);
  const NO_PARENT = "__root__";
  const [parent, setParent] = useState("");
  const [iconOpen, setIconOpen] = useState(false);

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

  useEffect(() => {
    if (!open) return;
    reset(editing ? { name: editing.name, icon: editing.icon || undefined } : {});
    setParent(editing?.parent_id ?? "");
    setIconOpen(false);
  }, [open, editing, reset]);

  const hasChildren =
    categoryKind && !!editing && items.some((item) => item.parent_id === editing.id);
  const parentOptions = categoryKind
    ? items.filter((item) => !item.parent_id && item.id !== editing?.id)
    : [];

  const save = useMutation({
    mutationFn: async (values: { name: string; icon?: string }) => {
      const body = {
        name: values.name,
        ...(categoryKind && values.icon ? { icon: values.icon } : {}),
        ...(categoryKind ? { parent_id: parent } : {}),
      };
      if (editing) {
        const { error } = await api.PATCH("/dictionary/{id}", {
          params: { path: { id: editing.id } },
          body,
        });
        if (error) throw error;
      } else {
        const { error } = await api.POST("/dictionary", { body: { ...body, kind } });
        if (error) throw error;
      }
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["dictionary"] });
      void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
      void queryClient.invalidateQueries({ queryKey: ["equipment"] });
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
      toast.success(
        editing
          ? t("toast.dictionarySaved", { kind: kindLabel })
          : t("toast.dictionaryCreated", { kind: kindLabel }),
      );
      onOpenChange(false);
      onSaved();
    },
    onError: (err) => toast.error(errorText(err)),
  });

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>
            {editing
              ? t("categories.editTitle", { kind: kindLabel })
              : t("categories.newTitle", { kind: kindLabel })}
          </DialogTitle>
        </DialogHeader>
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => void handleSubmit((v) => save.mutate(v))(e)}
        >
          {categoryKind ? (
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
                    <span className="text-sm">{icon || t("categories.chooseIcon")}</span>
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
          ) : null}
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
          {categoryKind ? (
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
                  {parentOptions.map((item) => (
                    <SelectItem key={item.id} value={item.id}>
                      {item.name}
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

export function CategoryPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [dialog, setDialog] = useState<{ open: boolean; editing: DictionaryItem | null }>({
    open: false,
    editing: null,
  });
  const [deleteTarget, setDeleteTarget] = useState<DictionaryItem | null>(null);
  const [kind, setKind] = useState<DictionaryKind>("subscription_category");

  const { data, isPending, isError, error, refetch, isFetching } = useDictionary(kind);

  const remove = useMutation({
    mutationFn: async (item: DictionaryItem) => {
      const { error } = await api.DELETE("/dictionary/{id}", {
        params: { path: { id: item.id } },
      });
      if (error) throw error;
    },
    onSuccess: (_data, item) => {
      void queryClient.invalidateQueries({ queryKey: ["dictionary"] });
      void queryClient.invalidateQueries({ queryKey: ["subscriptions"] });
      void queryClient.invalidateQueries({ queryKey: ["equipment"] });
      void queryClient.invalidateQueries({ queryKey: ["analytics"] });
      toast.success(
        t("toast.dictionaryRemoved", { kind: t(`categories.kind.${item.kind}`) }),
      );
      setDeleteTarget(null);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const items = data ?? [];
  const rows = useMemo(() => {
    if (isCategoryKind(kind)) {
      return dictionaryTree(items).flatMap((parent) => [
        {
          item: parent,
          depth: 0,
          childCount: parent.children.length,
          count: parent.item_count + parent.children.reduce((n, c) => n + c.item_count, 0),
        },
        ...parent.children.map((child) => ({
          item: child,
          depth: 1,
          childCount: 0,
          count: child.item_count,
        })),
      ]);
    }
    return items.map((item) => ({
      item,
      depth: 0,
      childCount: 0,
      count: item.item_count,
    }));
  }, [items, kind]);

  const countLabel = (): string => {
    switch (kind) {
      case "subscription_category":
        return t("categories.subscriptions");
      case "equipment_category":
        return t("categories.items");
      default:
        return t("categories.usage");
    }
  };

  const newItem = () => setDialog({ open: true, editing: null });

  return (
    <div className="flex flex-col gap-4">
      <PageHeader
        title={t("categories.title")}
        actions={
          <>
            <RefreshButton onClick={() => void refetch()} fetching={isFetching} />
            <Button size="sm" onClick={newItem}>
              <PlusIcon />
              {t("categories.new")}
            </Button>
          </>
        }
      />

      <Tabs value={kind} onValueChange={(value) => setKind(value as DictionaryKind)}>
        <TabsList className="h-auto overflow-x-auto overflow-y-hidden">
          {KINDS.map((value) => (
            <TabsTrigger key={value} value={value}>
              {t(`categories.kind.${value}`)}
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>

      {!isPending && !isError ? (
        <p className="text-muted-foreground -mt-2 text-sm">
          {t("common.total", { count: items.length })}
        </p>
      ) : null}

      {/* Four mutually exclusive states in one bordered container. */}
      <div className="overflow-hidden rounded-lg border">
        {isPending ? (
          <TableSkeleton cols={3} />
        ) : isError ? (
          <ErrorState
            message={String((error as { error?: { msg?: string } })?.error?.msg ?? error)}
            onRetry={() => void refetch()}
          />
        ) : items.length === 0 ? (
          <EmptyState
            icon={<TagsIcon />}
            title={t("categories.empty")}
            bordered={false}
            action={
              <Button variant="outline" size="sm" onClick={newItem}>
                {t("categories.new")}
              </Button>
            }
          />
        ) : (
          <Table>
            <TableHeader>
              <TableRow data-head="true">
                <TableStickyCell corner="tl" className="w-full">
                  {t("categories.name")}
                </TableStickyCell>
                <TableHead>{countLabel()}</TableHead>
                <TableActionCell corner="tr">{t("categories.actions")}</TableActionCell>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row, i) => (
                <TableRow key={row.item.id}>
                  <TableStickyCell
                    corner={i === rows.length - 1 ? "bl" : undefined}
                    className="w-full"
                  >
                    {/* Children are shown by indentation + a lighter
                        treatment; no tree glyph. */}
                    <span
                      className={
                        row.depth === 1
                          ? "flex items-center gap-2 pl-7"
                          : "flex items-center gap-2"
                      }
                    >
                      {isCategoryKind(kind) ? (
                        <CategoryIcon
                          name={row.item.icon}
                          className={
                            row.depth === 1
                              ? "text-muted-foreground/60 size-4 shrink-0"
                              : "text-muted-foreground size-4 shrink-0"
                          }
                        />
                      ) : null}
                      <span className={row.depth === 1 ? "text-muted-foreground" : undefined}>
                        {row.item.name}
                      </span>
                      {row.childCount > 0 ? (
                        <span className="text-muted-foreground text-xs">
                          {t("categories.childCount", { count: row.childCount })}
                        </span>
                      ) : null}
                    </span>
                  </TableStickyCell>
                  <TableCell className="tabular-nums">
                    {isCategoryKind(kind) && row.count > 0 ? (
                      <Link
                        to={
                          kind === "subscription_category"
                            ? `/subscriptions?category=${row.item.id}`
                            : `/equipment?category=${row.item.id}`
                        }
                        className={`${countPillClass} hover:bg-accent`}
                        title={
                          kind === "subscription_category"
                            ? t("categories.viewSubscriptions", { name: row.item.name })
                            : t("categories.viewEquipment", { name: row.item.name })
                        }
                      >
                        {row.count}
                      </Link>
                    ) : (
                      <span className={countPillClass}>
                        {row.count}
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
                            onClick={() => setDialog({ open: true, editing: row.item })}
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
                            onClick={() => setDeleteTarget(row.item)}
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

      <DictionaryDialog
        open={dialog.open}
        editing={dialog.editing}
        items={items}
        kind={dialog.editing?.kind ?? kind}
        onOpenChange={(open) => !open && setDialog({ open: false, editing: null })}
        onSaved={() => void refetch()}
      />

      <ConfirmDialog
        open={!!deleteTarget}
        onOpenChange={(open) => !open && setDeleteTarget(null)}
        title={t("common.confirmDelete", { name: deleteTarget?.name ?? "" })}
        description={deleteTarget ? t(deleteHintKey(deleteTarget.kind)) : ""}
        confirmLabel={t("common.delete")}
        destructive
        onConfirm={() => deleteTarget && remove.mutate(deleteTarget)}
      />
    </div>
  );
}

export const Component = CategoryPage;
