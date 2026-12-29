type PagedResponse = {
  pagination?: {
    currentPage?: number
    totalPages?: number
  }
}

/** `getNextPageParam` for the page-number pagination every enterprise list endpoint returns. */
export function nextPageNumber(lastPage: PagedResponse) {
  const currentPage = lastPage.pagination?.currentPage ?? 0
  const totalPages = lastPage.pagination?.totalPages ?? 0
  return currentPage < totalPages ? currentPage + 1 : undefined
}
