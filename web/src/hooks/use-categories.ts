import { useQuery } from "@tanstack/react-query";

import { api, type Category } from "@/lib/api-client";

export type CategoryScope = "subscription" | "equipment";

/**
 * Workspace categories (reference data) plus the live count of what they
 * group. Scope separates the subscription list from the equipment list.
 */
export function useCategories(scope?: CategoryScope) {
  return useQuery({
    queryKey: ["categories", scope ?? "all"],
    queryFn: async (): Promise<Category[]> => {
      const { data, error } = await api.GET("/categories", {
        params: { query: scope ? { scope } : {} },
      });
      if (error) throw error;
      return data?.categories ?? [];
    },
  });
}

export interface CategoryNode extends Category {
  children: Category[];
}

/**
 * Groups the flat category list into a two-level tree (parents sorted by
 * sort_order then name). Categories whose parent is missing stay at the
 * top level rather than disappearing.
 */
export function categoryTree(categories: Category[]): CategoryNode[] {
  const byOrder = (a: Category, b: Category) =>
    a.sort_order - b.sort_order || a.name.localeCompare(b.name);

  const childrenOf = new Map<string, Category[]>();
  for (const c of categories) {
    if (!c.parent_id) continue;
    const list = childrenOf.get(c.parent_id) ?? [];
    list.push(c);
    childrenOf.set(c.parent_id, list);
  }

  return categories
    .filter((c) => !c.parent_id)
    .sort(byOrder)
    .map((c) => ({ ...c, children: (childrenOf.get(c.id) ?? []).sort(byOrder) }));
}

/**
 * Display label for a category id. Second-level categories include their
 * parent ("Parent · Child") so list rows show the same path as the
 * equipment list. Returns undefined when the id is missing or unknown.
 */
export function categoryLabel(
  categories: Category[],
  categoryId?: string | null,
): string | undefined {
  if (!categoryId) return undefined;
  const category = categories.find((c) => c.id === categoryId);
  if (!category) return undefined;
  const parent = category.parent_id
    ? categories.find((c) => c.id === category.parent_id)
    : undefined;
  return parent ? `${parent.name} · ${category.name}` : category.name;
}
