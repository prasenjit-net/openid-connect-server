import { useEffect, useRef, useState } from "react";
import { ApiError } from "../lib/api";

/**
 * Counts down the time the server asked to wait after too many attempts.
 * `onEnd` runs when it is over, to clear the message that asked for it.
 */
export function useRetryAfter(onEnd: () => void) {
  const [until, setUntil] = useState(0);
  const [wait, setWait] = useState(0);
  const end = useRef(onEnd);
  useEffect(() => { end.current = onEnd; });
  useEffect(() => {
    if (!until) return;
    const timer = setInterval(() => {
      const left = Math.max(0, Math.ceil((until - Date.now()) / 1000));
      setWait(left);
      if (left === 0) { setUntil(0); end.current(); }
    }, 250);
    return () => clearInterval(timer);
  }, [until]);
  return {
    wait,
    /** Starts the countdown if this error asks for one. */
    start: (error: unknown) => {
      const seconds = error instanceof ApiError ? error.retryAfter ?? 0 : 0;
      setWait(seconds); setUntil(seconds > 0 ? Date.now() + seconds * 1000 : 0);
    },
    clear: () => { setWait(0); setUntil(0); },
  };
}
