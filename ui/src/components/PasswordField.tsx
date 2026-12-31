import { useId, useState } from "react";

const MIN = 12;

/** A password input that can be shown. With `isNew`, it says how long the password must be. */
export default function PasswordField({ label, value, onChange, isNew = false, confirms = false, autoFocus }: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  /** A password being chosen, rather than one the server already knows. */
  isNew?: boolean;
  /** Repeats a new password, so needs no advice of its own. */
  confirms?: boolean;
  autoFocus?: boolean;
}) {
  const id = useId();
  const [shown, setShown] = useState(false);
  const length = Array.from(value).length;
  const advise = isNew && !confirms;
  return <div className="flex flex-col gap-1.5">
    <label htmlFor={id} className="text-sm font-semibold">{label}</label>
    <div className="relative">
      <input id={id} className="input pr-16" type={shown ? "text" : "password"} autoComplete={isNew ? "new-password" : "current-password"} autoCapitalize="none" spellCheck={false} autoFocus={autoFocus} aria-describedby={advise ? `${id}-help` : undefined} required minLength={isNew ? MIN : undefined} maxLength={128} value={value} onChange={(e) => onChange(e.target.value)} />
      <button type="button" className="absolute inset-y-1 right-1 cursor-pointer rounded-lg px-3 text-sm font-semibold text-accent hover:bg-surface-2" title={shown ? "Hide the characters" : "Show the characters"} onClick={() => setShown(!shown)}>{shown ? "Hide" : "Show"}</button>
    </div>
    {advise && <>
      <div aria-hidden="true" className="h-1.5 overflow-hidden rounded-full bg-line"><div className={`h-full rounded-full transition-[width] ${length < MIN ? "bg-mark" : "bg-ok"}`} style={{ width: `${Math.min(100, (length / MIN) * 100)}%` }} /></div>
      <p id={`${id}-help`} className="text-xs text-ink-faint">{length === 0 ? "Use 12–128 characters." : length < MIN ? `${length} of at least ${MIN} characters.` : `${length} characters. Long enough.`}</p>
    </>}
  </div>;
}
