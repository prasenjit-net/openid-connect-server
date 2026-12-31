import { type ChangeEvent, useEffect, useRef, useState } from "react";

const TYPING_PAUSE = 200;

/** A search box that searches while you type. `onSearch` puts the search in the page address, and `q` is what the address has. */
export function useSearchBox(q: string, onSearch: (q: string) => void) {
  const [text, setText] = useState(q);
  const [sent, setSent] = useState(q);
  const [seen, setSeen] = useState(q);
  if (seen !== q) {
    setSeen(q);
    // Changed by a link or the Back button, and not by this box.
    if (q !== sent) { setText(q); setSent(q); }
  }
  const latest = useRef(onSearch);
  useEffect(() => { latest.current = onSearch; });
  const timer = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  return {
    value: text,
    onChange: (event: ChangeEvent<HTMLInputElement>) => {
      const next = event.target.value;
      setText(next);
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(() => { setSent(next.trim()); latest.current(next.trim()); }, TYPING_PAUSE);
    },
  };
}
