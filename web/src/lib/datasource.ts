import { useQuery } from "@tanstack/react-query";

import {
  api,
  type DataSource,
  type DataSourceProvider,
  type IconSearchResult,
} from "@/lib/api-client";

export type DataSourceKind = "exchange_rate" | "icon";

/** Workspace data sources of one kind (exchange rates or icons). */
export function useDataSources(kind: DataSourceKind) {
  return useQuery({
    queryKey: ["data-sources", kind],
    queryFn: async () => {
      const { data, error } = await api.GET("/data-sources", {
        params: { query: { kind } },
      });
      if (error) throw error;
      return data.data_sources as DataSource[];
    },
  });
}

/** Registered drivers and the config fields the management UI renders. */
export function useDataSourceProviders(kind: DataSourceKind) {
  return useQuery({
    queryKey: ["data-source-providers", kind],
    queryFn: async () => {
      const { data, error } = await api.GET("/data-sources/providers", {
        params: { query: { kind } },
      });
      if (error) throw error;
      return data.providers as DataSourceProvider[];
    },
    staleTime: 5 * 60 * 1000,
  });
}

/**
 * Icon search through the workspace's active icon source. Server-side
 * results are cached per driver+query (24h default), so repeated
 * searches are cheap.
 */
export function useIconSearch(query: string, enabled: boolean) {
  const q = query.trim();
  return useQuery({
    queryKey: ["icon-search", q],
    queryFn: async () => {
      const { data, error } = await api.GET("/icons/search", {
        params: { query: { q } },
      });
      if (error) throw error;
      return data.icons as IconSearchResult[];
    },
    enabled: enabled && q.length > 0,
    staleTime: 24 * 60 * 60 * 1000,
  });
}