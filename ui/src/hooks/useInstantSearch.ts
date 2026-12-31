import { useCallback, useEffect, useRef, useState } from "react";

const TYPING_PAUSE = 250;

/**
 * A paged list that follows its filters as they change. Keep it above the
 * routes that share the list, so that going back shows the same results.
 */
export function useInstantSearch<Filters, Result>(initial: Filters, fetchPage: (filters: Filters, page: number, signal: AbortSignal) => Promise<Result>, failure: string) {
  const [draft, setFilters] = useState(initial);
  const [result, setResult] = useState<Result | null>(null);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const shown = useRef(initial);
  const timer = useRef<number | undefined>(undefined);
  const request = useRef<AbortController | null>(null);

  const stop = useCallback(() => { window.clearTimeout(timer.current); request.current?.abort(); }, []);
  useEffect(() => stop, [stop]);

  const run = async (filters: Filters, page: number) => {
    stop();
    const controller = new AbortController();
    request.current = controller;
    setPending(true); setError("");
    try {
      const data = await fetchPage(filters, page, controller.signal);
      if (!controller.signal.aborted) { setResult(data); shown.current = filters; }
    } catch (error) {
      if (!controller.signal.aborted) setError(error instanceof Error ? error.message : failure);
    } finally {
      if (!controller.signal.aborted) setPending(false);
    }
  };
  const schedule = (filters: Filters, delay: number) => {
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => void run(filters, 1), delay);
  };

  return {
    draft, result, setResult, pending, error,
    /** Changes the filters and searches after a pause in typing. */
    setDraft: (filters: Filters) => { setFilters(filters); schedule(filters, TYPING_PAUSE); },
    /** Searches at once, for people who press Enter. */
    search: () => schedule(draft, 0),
    goToPage: (page: number) => void run(shown.current, page),
    /** Call when the list is shown. Loads it unless it is already there. */
    show: () => { if (!result) schedule(draft, 0); },
    /** Forgets the results, so that the list loads again when next shown. */
    reset: () => { stop(); setPending(false); setResult(null); },
  };
}
