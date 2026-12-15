import { useEffect, useState, type ReactNode } from "react";
import { useSearchParams } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { format, parseISO } from "date-fns";
import {
  ArchiveIcon,
  LayersIcon,
  PencilIcon,
  PlusIcon,
  RotateCcwIcon,
  SearchIcon,
  SmartphoneIcon,
  Trash2Icon,
} from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import { api, errorText, type Equipment } from "@/lib/api-client";
import { dictionaryLabel as categoryPath, useDictionary } from "@/hooks/use-dictionary";
import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { usePagination } from "@/hooks/use-pagination";
import { EmptyState } from "@/components/feedback/EmptyState";
import { ErrorState } from "@/components/feedback/ErrorState";
import { RefreshButton } from "@/components/feedback/RefreshButton";
import { PageHeader } from "@/components/layout/PageHeader";
import { BillingCycleBadge, MoneyDisplay } from "@/components/data-display/money";
import { EntityIcon } from "@/components/data-display/EntityIcon";
import { CategoryFilter } from "@/components/data-display/CategoryFilter";
import { TagBadges } from "@/components/data-display/TagBadges";
import { ArchivedToggle, type ArchiveScope } from "@/components/data-display/ArchivedToggle";
import { StatusBadge } from "@/components/data-display/StatusBadge";
import { Pagination } from "@/components/data-display/Pagination";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { Sheet, SheetContent } from "@/components/ui/sheet";
import { ConfirmDialog } from "@/components/feedback/ConfirmDialog";
import { DatePicker } from "@/components/ui/date-picker";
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
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableActionCell,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  TableStickyCell,
} from "@/components/ui/table";
import { TableSkeleton } from "@/components/data-display/TableSkeleton";
import { ViewModeToggle } from "@/components/data-display/ViewModeToggle";
import { useViewMode } from "@/hooks/use-view-mode";

import { EquipmentForm, type EquipmentFormValues } from "./EquipmentForm";

const SORTS = ["purchase_desc", "daily_desc", "daily_asc", "price_desc", "name"] as const;
type Sort = (typeof SORTS)[number];

const DEFAULT_SORT = "__default__";

function bundleBadge(name?: string) {
  return name ? (
    <Badge variant="muted" title={name} className="max-w-48">
      <LayersIcon aria-hidden />
      <span className="truncate">{name}</span>
    </Badge>
  ) : null;
}

const statusTones: Record<string, "success" | "muted" | "info" | "warning" | "danger"> = {
  in_use: "success",
  idle: "muted",
  retired: "info",
  sold: "warning",
  lost: "danger",
};

/** Equipment page: what the big purchases cost per day. */
export function EquipmentPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const { page, pageSize, setPage, setPageSize } = usePagination();

  // Multi-select category filter lives in the URL: ?category=<id>&...
  const [searchParams, setSearchParams] = useSearchParams();
  const categoryIds = searchParams.getAll("category");
  const setCategoryIds = (ids: string[]) => {
    const next = new URLSearchParams(searchParams);
    next.delete("category");
    for (const id of ids) next.append("category", id);
    setSearchParams(next, { replace: true });
    setPage(1);
  };
  const [sort, setSort] = useState<string>(DEFAULT_SORT);
  const [statusScope, setStatusScope] = useState<ArchiveScope>("active");
  const archivedOnly = statusScope === "archived";
  const [search, setSearch] = useState("");
  const q = useDebouncedValue(search.trim());

  const [createOpen, setCreateOpen] = useState(false);
  const [editTarget, setEditTarget] = useState<Equipment | null>(null);
  const [detailTarget, setDetailTarget] = useState<Equipment | null>(null);
  const [retireTarget, setRetireTarget] = useState<Equipment | null>(null);
  const [reactivateTarget, setReactivateTarget] = useState<Equipment | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<Equipment | null>(null);
  // List vs cards; the choice is remembered per page.
  const [view, setView] = useViewMode("equipment");

  const { data, isPending, isError, error, refetch, isFetching } = useQuery({
    queryKey: ["equipment", page, pageSize, statusScope, categoryIds, sort, q],
    queryFn: async () => {
      const { data, error } = await api.GET("/equipment", {
        params: {
          query: {
            page,
            page_size: pageSize,
            ...(statusScope === "archived"
              ? { archived: true }
              : statusScope === "active"
                ? { archived: false }
                : {}),
            ...(categoryIds.length ? { category_id: categoryIds } : {}),
            ...(sort !== DEFAULT_SORT ? { sort: sort as Sort } : {}),
            ...(q ? { q } : {}),
          },
        },
      });
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });

  const { data: dictionary = [] } = useDictionary();
  const categories = dictionary.filter((item) => item.kind === "equipment_category");
  const categoryIconById = new Map(categories.map((c) => [c.id, c.icon]));
  const items = data?.equipment ?? [];
  const total = data?.total ?? 0;

  // A page can become empty after deleting/retiring its last row; step back
  // instead of showing an empty table.
  useEffect(() => {
    if (!isPending && !isError && total > 0 && items.length === 0 && page > 1) {
      setPage(page - 1);
    }
  }, [isPending, isError, total, items.length, page, setPage]);

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ["equipment"] });
    void queryClient.invalidateQueries({ queryKey: ["dictionary"] });
    void queryClient.invalidateQueries({ queryKey: ["analytics"] });
  };

  const body = (values: EquipmentFormValues) => ({
    name: values.name,
    category_id: values.category_id ?? "",
    bundle_name: values.bundle_name ?? "",
    image_url: values.image_url ?? "",
    brand: values.brand ?? "",
    model: values.model ?? "",
    serial_number: values.serial_number ?? "",
    purchase_date: values.purchase_date,
    purchase_price: values.purchase_price,
    currency: values.currency,
    vendor: values.vendor ?? "",
    notes: values.notes ?? "",
    tags: values.tags ?? [],
    warranty_end: values.warranty_end ?? "",
    expected_lifespan_months: values.expected_lifespan_months
      ? Number(values.expected_lifespan_months)
      : 0,
  });

  const create = useMutation({
    mutationFn: async (values: EquipmentFormValues) => {
      const { data, error } = await api.POST("/equipment", { body: body(values) });
      if (error) throw error;
      return data;
    },
    onSuccess: () => {
      toast.success(t("equipment.created"));
      invalidate();
      setCreateOpen(false);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const update = useMutation({
    mutationFn: async ({ id, values }: { id: string; values: EquipmentFormValues }) => {
      const { data, error } = await api.PATCH("/equipment/{id}", {
        params: { path: { id } },
        body: body(values),
      });
      if (error) throw error;
      return data;
    },
    onSuccess: () => {
      toast.success(t("equipment.saved"));
      invalidate();
      setEditTarget(null);
      setDetailTarget(null);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const retire = useMutation({
    mutationFn: async ({
      id,
      status,
      retiredAt,
      resale,
    }: {
      id: string;
      status: string;
      retiredAt: string;
      resale: string;
    }) => {
      const { data, error } = await api.PATCH("/equipment/{id}", {
        params: { path: { id } },
        body: { status, retired_at: retiredAt, resale_amount: resale },
      });
      if (error) throw error;
      return data;
    },
    onSuccess: () => {
      toast.success(t("equipment.retiredToast"));
      invalidate();
      setRetireTarget(null);
      setDetailTarget(null);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const reactivate = useMutation({
    mutationFn: async (id: string) => {
      const { data, error } = await api.PATCH("/equipment/{id}", {
        params: { path: { id } },
        body: { status: "in_use" },
      });
      if (error) throw error;
      return data;
    },
    onSuccess: () => {
      toast.success(t("equipment.reactivatedToast"));
      invalidate();
      setDetailTarget(null);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const remove = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/equipment/{id}", { params: { path: { id } } });
      if (error) throw error;
    },
    onSuccess: () => {
      toast.success(t("equipment.deleted"));
      invalidate();
      setDeleteTarget(null);
      setDetailTarget(null);
    },
    onError: (err) => toast.error(errorText(err)),
  });

  const categoryLabel = (e: Equipment) => {
    return categoryPath(categories, e.category_id) || e.category_name || t("equipment.noCategory");
  };
  const statusPill = (s: string) => (
    <StatusBadge tone={statusTones[s] ?? "info"} label={t(`equipment.status.${s}`, s)} />
  );
  const isTerminal = (s: string) => s === "retired" || s === "sold" || s === "lost";

  // Shared by the table rows and the card view.
  const actionsFor = (e: Equipment) => (
<div className="flex justify-end gap-1">
  {isTerminal(e.status) ? (
    <Button
      variant="ghost"
      size="icon-sm"
      aria-label={t("equipment.reactivate")}
      onClick={(ev) => {
        ev.stopPropagation();
        setReactivateTarget(e);
      }}
    >
      <RotateCcwIcon />
    </Button>
  ) : (
    <>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={t("equipment.edit")}
        onClick={(ev) => {
          ev.stopPropagation();
          setEditTarget(e);
        }}
      >
        <PencilIcon />
      </Button>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={t("equipment.retireAction")}
        onClick={(ev) => {
          ev.stopPropagation();
          setRetireTarget(e);
        }}
      >
        <ArchiveIcon />
      </Button>
    </>
  )}
  <Button
    variant="destructive-ghost"
    size="icon-sm"
    aria-label={t("equipment.delete")}
    onClick={(ev) => {
      ev.stopPropagation();
      setDeleteTarget(e);
    }}
  >
    <Trash2Icon />
  </Button>
</div>
  );

  return (
    <div className="flex flex-col gap-4">
      <PageHeader
        title={t("equipment.title")}
        actions={
          <>
            <RefreshButton onClick={() => void refetch()} fetching={isFetching} />
            {!archivedOnly && (
              <Button size="sm" onClick={() => setCreateOpen(true)}>
                <PlusIcon />
                {t("equipment.new")}
              </Button>
            )}
          </>
        }
      />

      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-0 max-w-xs flex-1">
          <SearchIcon
            className="text-muted-foreground absolute top-1/2 left-2.5 size-4 -translate-y-1/2"
            aria-hidden
          />
          <Input
            value={search}
            onChange={(e) => {
              setSearch(e.target.value);
              setPage(1);
            }}
            placeholder={t("equipment.search")}
            className="pl-8"
            aria-label={t("equipment.search")}
          />
        </div>
        <div className="ml-auto flex flex-wrap items-center justify-end gap-2">
          <ArchivedToggle
            value={statusScope}
            onChange={(next) => {
              setStatusScope(next);
              setPage(1);
            }}
            allLabel={t("common.all")}
            activeLabel={t("equipment.filterActive")}
            archivedLabel={t("equipment.filterArchived")}
            activeHint={t("equipment.filterActiveHint")}
            archivedHint={t("equipment.filterArchivedHint")}
          />
          <CategoryFilter
            categories={categories}
            value={categoryIds}
            onChange={setCategoryIds}
            label={t("equipment.category")}
          />
          <Select
            value={sort}
            onValueChange={(value) => {
              setSort(value);
              setPage(1);
            }}
          >
            <SelectTrigger className="w-44" aria-label={t("equipment.sortLabel")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={DEFAULT_SORT}>{t("equipment.sort.purchase_desc")}</SelectItem>
              {SORTS.filter((s) => s !== "purchase_desc").map((s) => (
                <SelectItem key={s} value={s}>
                  {t(`equipment.sort.${s}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <ViewModeToggle value={view} onChange={setView} />
        </div>
      </div>

      {/* List or cards, depending on the remembered preference. */}
      {isPending ? (
        view === "cards" ? (
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {Array.from({ length: 6 }).map((_, i) => (
              <Skeleton key={i} className="h-40 rounded-xl" />
            ))}
          </div>
        ) : (
          <div className="overflow-hidden rounded-lg border">
            <TableSkeleton cols={7} />
          </div>
        )
      ) : isError ? (
        <div className="overflow-hidden rounded-lg border">
          <ErrorState
            message={String((error as { error?: { msg?: string } })?.error?.msg ?? error)}
            onRetry={() => void refetch()}
          />
        </div>
      ) : total === 0 ? (
        <div className="overflow-hidden rounded-lg border">
          <EmptyState
            icon={<SmartphoneIcon />}
            title={
              q || categoryIds.length > 0
                ? t("equipment.noMatches")
                : archivedOnly
                  ? t("equipment.emptyArchived")
                  : t("equipment.empty")
            }
            description={
              q || categoryIds.length > 0 || archivedOnly ? undefined : t("equipment.emptyHint")
            }
            bordered={false}
            action={
              q || categoryIds.length > 0 || archivedOnly ? undefined : (
                <Button variant="outline" size="sm" onClick={() => setCreateOpen(true)}>
                  {t("equipment.new")}
                </Button>
              )
            }
          />
        </div>
      ) : view === "cards" ? (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {items.map((e) => (
            <Card
              key={e.id}
              data-testid="equipment-card"
              className="cursor-pointer gap-3 px-4 py-4 transition-colors"
              onClick={() => setDetailTarget(e)}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2.5">
                  <EntityIcon
                    src={e.image_url}
                    categoryIcon={categoryIconById.get(e.category_id ?? "")}
                    className="bg-muted size-10"
                  />
                  <div className="min-w-0">
                    <p className="truncate text-sm font-medium">{e.name}</p>
                    <p className="text-muted-foreground truncate text-xs">
                      {[e.brand, e.model].filter(Boolean).join(" · ") || categoryLabel(e)}
                    </p>
                    <TagBadges tags={e.tags} className="mt-1" />
                  </div>
                </div>
                {statusPill(e.status)}
              </div>

              <div className="flex items-end justify-between gap-2">
                <div className="flex flex-col">
                  <span className="flex flex-wrap items-baseline gap-1.5">
                    <MoneyDisplay
                      amount={e.monthly_cost}
                      currency={e.currency}
                      className="text-base font-semibold tabular-nums"
                    />
                    <BillingCycleBadge interval={1} unit="month" />
                  </span>
                </div>
                <div className="flex flex-col text-right">
                  <span className="text-muted-foreground text-xs">{t("equipment.daysHeld")}</span>
                  <span className="text-sm tabular-nums">
                    {t("equipment.daysUnit", { count: e.days_held ?? 0 })}
                  </span>
                </div>
              </div>

              <div className="text-muted-foreground flex flex-wrap items-center justify-between gap-2 text-xs">
                <span className="flex min-w-0 flex-wrap items-center gap-1.5">
                  <span>{categoryLabel(e)}</span>
                  {bundleBadge(e.bundle_name)}
                </span>
                <span>{e.purchase_date.slice(0, 10)}</span>
              </div>

              <div className="border-t pt-2">{actionsFor(e)}</div>
            </Card>
          ))}
        </div>
      ) : (
        <div className="overflow-hidden rounded-lg border">
          <Table>
            <TableHeader>
              <TableRow data-head="true">
                <TableStickyCell corner="tl">{t("equipment.name")}</TableStickyCell>
                <TableHead>{t("equipment.category")}</TableHead>
                <TableHead>{t("equipment.purchaseDate")}</TableHead>
                <TableHead className="text-right">{t("equipment.price")}</TableHead>
                <TableHead className="text-right">{t("equipment.daysHeld")}</TableHead>
                <TableHead className="text-right">{t("equipment.dailyCost")}</TableHead>
                <TableHead>{t("equipment.statusLabel")}</TableHead>
                <TableActionCell corner="tr">{t("equipment.actions")}</TableActionCell>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((e) => (
                <TableRow
                  key={e.id}
                  className="cursor-pointer"
                  onClick={() => setDetailTarget(e)}
                >
                  <TableStickyCell corner="bl">
                    <div className="flex items-center gap-2">
                      <EntityIcon
                        src={e.image_url}
                        categoryIcon={categoryIconById.get(e.category_id ?? "")}
                        className="size-5"
                      />
                      <div className="flex flex-col">
                        <span>{e.name}</span>
                        <span className="text-muted-foreground text-xs">
                          {[e.brand, e.model].filter(Boolean).join(" · ") || e.category_name}
                        </span>
                      </div>
                    </div>
                  </TableStickyCell>
                  <TableCell>
                    <div className="flex flex-col items-start gap-1">
                      <span>{categoryLabel(e)}</span>
                      {bundleBadge(e.bundle_name)}
                      <TagBadges tags={e.tags} />
                    </div>
                  </TableCell>
                  <TableCell className="tabular-nums">{e.purchase_date.slice(0, 10)}</TableCell>
                  <TableCell className="text-right tabular-nums">
                    <MoneyDisplay amount={e.purchase_price} currency={e.currency} />
                  </TableCell>
                  <TableCell className="text-right tabular-nums">{e.days_held}</TableCell>
                  <TableCell className="text-right tabular-nums">
                    <MoneyDisplay amount={e.daily_cost} currency={e.currency} />
                  </TableCell>
                  <TableCell>{statusPill(e.status)}</TableCell>
                  <TableActionCell corner="br">
                    {actionsFor(e)}
                  </TableActionCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      {total > 0 && (
        <Pagination
          page={page}
          pageSize={pageSize}
          total={total}
          onPage={setPage}
          onPageSize={(s) => {
            setPageSize(s);
            setPage(1);
          }}
        />
      )}

      {/* Create / edit */}
      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{t("equipment.createTitle")}</DialogTitle>
          </DialogHeader>
          <EquipmentForm
            submitting={create.isPending}
            submitLabel={t("equipment.new")}
            cancelLabel={t("common.cancel")}
            onSubmit={(values) => create.mutate(values)}
            onCancel={() => setCreateOpen(false)}
          />
        </DialogContent>
      </Dialog>

      <Dialog open={!!editTarget} onOpenChange={(open) => !open && setEditTarget(null)}>
        <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{t("equipment.editTitle")}</DialogTitle>
          </DialogHeader>
          {editTarget ? (
            <EquipmentForm
              initial={editTarget}
              submitting={update.isPending}
              submitLabel={t("common.save")}
              cancelLabel={t("common.cancel")}
              onSubmit={(values) => update.mutate({ id: editTarget.id, values })}
              onCancel={() => setEditTarget(null)}
            />
          ) : null}
        </DialogContent>
      </Dialog>

      {detailTarget ? (
        <EquipmentDetail
          item={detailTarget}
          categoryIcon={categoryIconById.get(detailTarget.category_id ?? "")}
          categoryPath={categoryLabel(detailTarget)}
          onClose={() => setDetailTarget(null)}
          onEdit={() => {
            setEditTarget(detailTarget);
            setDetailTarget(null);
          }}
          onRetire={() => setRetireTarget(detailTarget)}
          onReactivate={() => setReactivateTarget(detailTarget)}
          onDelete={() => setDeleteTarget(detailTarget)}
        />
      ) : null}

      {retireTarget ? (
        <RetireDialog
          submitting={retire.isPending}
          onClose={() => setRetireTarget(null)}
          onSubmit={(status, retiredAt, resale) =>
            retire.mutate({ id: retireTarget.id, status, retiredAt, resale })
          }
        />
      ) : null}

      <ConfirmDialog
        open={!!deleteTarget}
        onOpenChange={(open) => !open && setDeleteTarget(null)}
        title={t("common.confirmDelete", { name: deleteTarget?.name ?? "" })}
        description={t("equipment.deleteDesc")}
        confirmLabel={t("equipment.delete")}
        destructive
        onConfirm={() => deleteTarget && remove.mutate(deleteTarget.id)}
      />

      <ConfirmDialog
        open={!!reactivateTarget}
        onOpenChange={(open) => !open && setReactivateTarget(null)}
        title={t("equipment.reactivateTitle", { name: reactivateTarget?.name ?? "" })}
        description={t("equipment.reactivateDesc")}
        confirmLabel={t("equipment.reactivate")}
        onConfirm={() => reactivateTarget && reactivate.mutate(reactivateTarget.id)}
      />
    </div>
  );
}

/** Read-only detail with the cost breakdown and life-cycle actions. */
function EquipmentDetail({
  item,
  categoryIcon,
  categoryPath,
  onClose,
  onEdit,
  onRetire,
  onReactivate,
  onDelete,
}: {
  item: Equipment;
  categoryIcon?: string;
  categoryPath?: string;
  onClose: () => void;
  onEdit: () => void;
  onRetire: () => void;
  onReactivate: () => void;
  onDelete: () => void;
}) {
  const { t } = useTranslation();
  const terminal = ["retired", "sold", "lost"].includes(item.status);
  const lifespanDays = (item.expected_lifespan_months ?? 0) * 30.4375;
  const progress =
    lifespanDays > 0 ? Math.min(100, Math.round((item.days_held / lifespanDays) * 100)) : 0;

  const bundleId = item.bundle_id ?? null;
  const { data: bundleData } = useQuery({
    queryKey: ["equipment", "bundle", bundleId],
    enabled: !!bundleId,
    queryFn: async () => {
      if (!bundleId) return null;
      const { data, error } = await api.GET("/equipment", {
        params: { query: { bundle_id: bundleId, page_size: 100 } },
      });
      if (error) throw error;
      return data as NonNullable<typeof data>;
    },
  });
  const bundleMembers = (bundleData?.equipment ?? []).filter(
    (member) => member.id !== item.id,
  );

  const row = (label: string, value: ReactNode) => (
    <div className="flex justify-between gap-4 py-2.5 text-sm">
      <span className="text-muted-foreground">{label}</span>
      <span className="text-right">{value}</span>
    </div>
  );

  return (
    <Sheet open onOpenChange={(open) => !open && onClose()}>
      <SheetContent
        side="right"
        resizable
        resizeLabel={t("common.resizeDrawer")}
        className="flex w-full max-w-full flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl"
      >
        <div className="detail-drawer-enter flex flex-1 flex-col gap-4 overflow-y-auto p-6">
        <DialogHeader className="pr-8">
          <DialogTitle className="flex flex-wrap items-center gap-2">
            <EntityIcon
              src={item.image_url}
              categoryIcon={categoryIcon}
              className="size-6"
            />
            {item.name}
            <StatusBadge
              tone={statusTones[item.status] ?? "info"}
              label={t(`equipment.status.${item.status}`, item.status)}
            />
          </DialogTitle>
          <DialogDescription>
            {[item.brand, item.model].filter(Boolean).join(" · ") ||
              categoryPath ||
              item.category_name ||
              t("equipment.noCategory")}
          </DialogDescription>
        </DialogHeader>

        {/* Actions under the title: edit/lifecycle on the left, delete alone on the right. */}
        <div className="flex flex-wrap items-center gap-2 border-b pb-4">
          <div className="flex flex-wrap items-center gap-2">
            <Button variant="outline" size="sm" onClick={onEdit}>
              <PencilIcon aria-hidden />
              {t("equipment.edit")}
            </Button>
            {terminal ? (
              <Button variant="outline" size="sm" onClick={onReactivate}>
                <RotateCcwIcon aria-hidden />
                {t("equipment.reactivate")}
              </Button>
            ) : (
              <Button variant="outline" size="sm" onClick={onRetire}>
                <ArchiveIcon aria-hidden />
                {t("equipment.retireAction")}
              </Button>
            )}
          </div>
          <Button
            variant="destructive-outline"
            size="sm"
            className="ml-auto"
            onClick={onDelete}
          >
            <Trash2Icon aria-hidden />
            {t("equipment.delete")}
          </Button>
        </div>

        <div className="grid grid-cols-1 gap-4">
          <Card>
            <CardHeader>
              <CardTitle>{t("equipment.costSection")}</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-5">
              {/* Headline: what it costs per day, with the monthly figure. */}
              <div className="flex flex-wrap items-end justify-between gap-x-4 gap-y-1">
                <div className="flex items-baseline gap-2">
                  <MoneyDisplay
                    amount={item.daily_cost}
                    currency={item.currency}
                    className="text-2xl font-semibold tabular-nums"
                  />
                  <span className="text-muted-foreground text-sm">
                    {t("equipment.perDay")}
                  </span>
                </div>
                <div className="text-muted-foreground flex items-center gap-1 text-xs">
                  <span>{t("equipment.monthlyCost")}</span>
                  <MoneyDisplay amount={item.monthly_cost} currency={item.currency} />
                </div>
              </div>

              {/* Lifespan progress, mirroring the subscription period bar. */}
              {lifespanDays > 0 ? (
                <div className="flex flex-col gap-1.5">
                  <div className="text-muted-foreground flex items-center justify-between text-xs">
                    <span>{t("equipment.lifespanProgress")}</span>
                    <span className="tabular-nums">
                      {item.days_held} / {Math.round(lifespanDays)} · {progress}%
                    </span>
                  </div>
                  <div className="bg-muted h-1.5 w-full overflow-hidden rounded-full">
                    <div
                      className="bg-primary h-full rounded-full transition-[width]"
                      style={{ width: `${progress}%` }}
                    />
                  </div>
                </div>
              ) : null}

              <div className="grid grid-cols-2 gap-4 sm:grid-cols-3">
                <Stat label={t("equipment.netCost")}>
                  <MoneyDisplay amount={item.net_cost} currency={item.currency} />
                </Stat>
                <Stat label={t("equipment.daysHeld")}>
                  {t("equipment.daysUnit", { count: item.days_held ?? 0 })}
                </Stat>
                {item.residual_value ? (
                  <Stat label={t("equipment.residual")}>
                    <MoneyDisplay amount={item.residual_value} currency={item.currency} />
                  </Stat>
                ) : null}
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>{t("equipment.metaSection")}</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-3 text-sm">
              <div className="divide-y divide-border">
                {row(t("equipment.purchaseDate"), item.purchase_date.slice(0, 10))}
                {row(
                  t("equipment.price"),
                  <MoneyDisplay amount={item.purchase_price} currency={item.currency} />,
                )}
                {row(
            t("equipment.category"),
            categoryPath || item.category_name || t("equipment.noCategory"),
          )}
                {item.tags.length > 0
                  ? row(t("tags.label"), <TagBadges tags={item.tags} />)
                  : null}
                {item.bundle_name
                  ? row(
                      t("equipment.bundle"),
                      <span className="flex justify-end">
                        {bundleBadge(item.bundle_name)}
                      </span>,
                    )
                  : null}
                {item.vendor ? row(t("equipment.vendor"), item.vendor) : null}
                {item.serial_number ? row(t("equipment.serial"), item.serial_number) : null}
                {item.warranty_end
                  ? row(t("equipment.warrantyEnd"), item.warranty_end.slice(0, 10))
                  : null}
                {item.retired_at
                  ? row(t("equipment.retireDate"), item.retired_at.slice(0, 10))
                  : null}
                {item.resale_amount
                  ? row(
                      t("equipment.resale"),
                      <MoneyDisplay amount={item.resale_amount} currency={item.currency} />,
                    )
                  : null}
              </div>
              {bundleMembers.length > 0 ? (
                <div className="flex flex-col gap-1.5">
                  <span className="text-muted-foreground text-sm">
                    {t("equipment.bundleMembers")}
                  </span>
                  <div className="flex flex-wrap gap-1.5">
                    {bundleMembers.map((member) => (
                      <Badge key={member.id} variant="muted" title={member.name}>
                        <LayersIcon aria-hidden />
                        <span className="max-w-48 truncate">{member.name}</span>
                      </Badge>
                    ))}
                  </div>
                </div>
              ) : null}
              {/* Notes keep their own full-width line and line breaks. */}
              {item.notes ? (
                <div className="flex flex-col gap-1">
                  <span className="text-muted-foreground text-sm">{t("equipment.notes")}</span>
                  <p className="whitespace-pre-wrap break-words text-sm">{item.notes}</p>
                </div>
              ) : null}
            </CardContent>
          </Card>
        </div>
        </div>
      </SheetContent>
    </Sheet>
  );
}

function Stat({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-0.5">
      <span className="text-muted-foreground text-xs">{label}</span>
      <span className="text-base font-semibold tabular-nums">{children}</span>
    </div>
  );
}

/** Retire / sell / lose an item: status, date and money recovered. */
function RetireDialog({
  submitting,
  onClose,
  onSubmit,
}: {
  submitting: boolean;
  onClose: () => void;
  onSubmit: (status: string, retiredAt: string, resale: string) => void;
}) {
  const { t } = useTranslation();
  const [status, setStatus] = useState("retired");
  const [retiredAt, setRetiredAt] = useState(format(new Date(), "yyyy-MM-dd"));
  const [resale, setResale] = useState("");

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t("equipment.retireTitle")}</DialogTitle>
          <DialogDescription>{t("equipment.retireDesc")}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-4">
          <div className="flex flex-col gap-2">
            <Label>{t("equipment.retireStatus")}</Label>
            <Select value={status} onValueChange={setStatus}>
              <SelectTrigger aria-label={t("equipment.retireStatus")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="retired">{t("equipment.status.retired")}</SelectItem>
                <SelectItem value="sold">{t("equipment.status.sold")}</SelectItem>
                <SelectItem value="lost">{t("equipment.status.lost")}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="eq-retire-date">{t("equipment.retireDate")}</Label>
            <DatePicker
              id="eq-retire-date"
              value={retiredAt}
              onChange={(next) => setRetiredAt(next ?? "")}
              clearable={false}
            />
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="eq-resale">{t("equipment.resale")}</Label>
            <Input
              id="eq-resale"
              inputMode="decimal"
              value={resale}
              onChange={(e) => setResale(e.target.value)}
              placeholder={t("equipment.resaleHint")}
            />
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button
            disabled={submitting || !retiredAt}
            onClick={() => onSubmit(status, retiredAt, resale.trim())}
          >
            {t("equipment.retireAction")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export const Component = EquipmentPage;

// parsing helper kept close to the page: the API returns ISO timestamps.
export function formatDay(iso: string): string {
  try {
    return format(parseISO(iso), "yyyy-MM-dd");
  } catch {
    return iso.slice(0, 10);
  }
}
