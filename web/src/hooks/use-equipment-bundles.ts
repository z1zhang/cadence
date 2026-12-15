import { useQuery } from "@tanstack/react-query";

import { api } from "@/lib/api-client";

export type EquipmentBundle = { id: string; name: string };

/**
 * Named equipment bundles that currently have at least one member. Used for
 * the datalist in the equipment form; a new name creates a bundle on save.
 */
export function useEquipmentBundles() {
  return useQuery({
    queryKey: ["equipment-bundles"],
    queryFn: async (): Promise<EquipmentBundle[]> => {
      const { data, error } = await api.GET("/equipment-bundles");
      if (error) throw error;
      return data?.bundles ?? [];
    },
  });
}
