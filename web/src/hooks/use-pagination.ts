import { useState } from "react";

/** List pagination state (blueprint §10.7). */
export function usePagination(initial = { page: 1, pageSize: 10 }) {
  const [page, setPage] = useState(initial.page);
  const [pageSize, setPageSize] = useState(initial.pageSize);
  return { page, pageSize, setPage, setPageSize };
}
