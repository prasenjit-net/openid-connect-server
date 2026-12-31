/** Filters as the search of an address. Empty ones and the first page go without saying. */
export function toSearch<T extends { page?: number }>(filters: T): Partial<T> {
  return Object.fromEntries(Object.entries(filters as object).filter(([key, value]) => value !== "" && !(key === "page" && value === 1))) as Partial<T>;
}
