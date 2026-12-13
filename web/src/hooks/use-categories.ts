import { useQuery } from "@tanstack/react-query";

import { api, type Category } from "@/lib/api-client";

/** Workspace categories (reference data, includes live subscription counts). */
export function useCategories() {
  return useQuery({
    queryKey: ["categories"],
    queryFn: async (): Promise<Category[]> => {
      const { data, error } = await api.GET("/categories");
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
