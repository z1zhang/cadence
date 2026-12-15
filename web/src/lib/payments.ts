import { api, type Payment } from "@/lib/api-client";

/** Load every page of the workspace payment ledger (or one subscription's). */
export async function fetchAllPayments(subscriptionId?: string) {
  const all: Payment[] = [];
  let page = 1;
  let total = 0;
  for (;;) {
    const { data, error } = await api.GET("/payments", {
      params: {
        query: {
          ...(subscriptionId ? { subscription_id: subscriptionId } : {}),
          page_size: 100,
          page,
        },
      },
    });
    if (error) throw error;
    const rows = data?.payments ?? [];
    all.push(...rows);
    total = data?.total ?? 0;
    if (rows.length === 0 || all.length >= total) break;
    page += 1;
  }
  return { payments: all, total };
}
