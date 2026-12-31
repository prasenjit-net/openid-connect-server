import { useState } from "react";

/** The contents of a filter form before it is sent. They follow the filters in use, for example when Back changes the page address. */
export function useFilterDraft<T>(filters: T): [draft: T, setDraft: (draft: T) => void] {
  const inUse = JSON.stringify(filters);
  const [state, setState] = useState({ inUse, draft: filters });
  const current = state.inUse === inUse ? state : { inUse, draft: filters };
  if (current !== state) setState(current);
  return [current.draft, (draft) => setState({ inUse, draft })];
}
