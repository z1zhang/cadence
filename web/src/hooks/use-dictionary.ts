import { useQuery } from "@tanstack/react-query";

import { api, type DictionaryItem } from "@/lib/api-client";

export type DictionaryKind = DictionaryItem["kind"];

/**
 * The workspace's configurable option lists (categories, brands, purchase
 * channels, bundles and tags). One small query feeds every select and the
 * management page.
 */
export function useDictionary(kind?: DictionaryKind) {
  return useQuery({
    queryKey: ["dictionary", kind ?? "all"],
    queryFn: async (): Promise<DictionaryItem[]> => {
      const { data, error } = await api.GET("/dictionary", {
        params: { query: kind ? { kind } : {} },
      });
      if (error) throw error;
      return data?.items ?? [];
    },
  });
}

export interface DictionaryNode extends DictionaryItem {
  children: DictionaryItem[];
}

/**
 * Groups a two-level category kind into a tree. Flat kinds should simply be
 * used as-is; parents that are missing from the list keep their children at
 * the top level rather than dropping them.
 */
export function dictionaryTree(items: DictionaryItem[]): DictionaryNode[] {
  const byOrder = (a: DictionaryItem, b: DictionaryItem) =>
    a.sort_order - b.sort_order || a.name.localeCompare(b.name);

  const childrenOf = new Map<string, DictionaryItem[]>();
  for (const item of items) {
    if (!item.parent_id) continue;
    const list = childrenOf.get(item.parent_id) ?? [];
    list.push(item);
    childrenOf.set(item.parent_id, list);
  }

  return items
    .filter((item) => !item.parent_id)
    .sort(byOrder)
    .map((item) => ({
      ...item,
      children: (childrenOf.get(item.id) ?? []).sort(byOrder),
    }));
}

/**
 * Display label for a dictionary id. Second-level categories include their
 * parent ("Parent · Child") so list rows show the same path everywhere.
 */
export function dictionaryLabel(
  items: DictionaryItem[],
  id?: string | null,
): string | undefined {
  if (!id) return undefined;
  const item = items.find((it) => it.id === id);
  if (!item) return undefined;
  const parent = item.parent_id
    ? items.find((it) => it.id === item.parent_id)
    : undefined;
  return parent ? `${parent.name} · ${item.name}` : item.name;
}
