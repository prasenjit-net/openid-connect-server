import { useEffect, useRef, useState } from "react";
import { useToast } from "../context/ToastContext";
import { IconCheck, IconCopy } from "../icons";

/** Icon button that copies `value`; `label` names what is being copied. */
export default function CopyButton({ value, label }: { value: string; label: string }) {
  const { push } = useToast();
  const [copied, setCopied] = useState(false);
  const timer = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(timer.current), []);

  const copy = async () => {
    try {
      // Undefined on plain-HTTP origins other than localhost, so this can throw.
      await navigator.clipboard.writeText(value);
    } catch {
      push("error", "Unable to copy. Select the text and copy it manually.");
      return;
    }
    setCopied(true);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setCopied(false), 2000);
  };

  return (
    <>
      <button type="button" className="icon-btn" aria-label={`Copy ${label}`} title={`Copy ${label}`} onClick={() => void copy()}>
        {copied ? <IconCheck size={16} className="text-ok" /> : <IconCopy size={16} />}
      </button>
      <span role="status" className="sr-only">{copied ? `${label} copied` : ""}</span>
    </>
  );
}
