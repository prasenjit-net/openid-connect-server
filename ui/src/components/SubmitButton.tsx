/** A form's main button. While the server asks to wait, it counts down instead. */
export default function SubmitButton({ label, busyLabel, busy, wait = 0, disabled = false }: { label: string; busyLabel: string; busy: boolean; wait?: number; disabled?: boolean }) {
  return <button type="submit" className="btn btn-primary w-full tabular-nums" disabled={busy || disabled || wait > 0}>
    {wait > 0 ? `Try again in ${Math.floor(wait / 60)}:${String(wait % 60).padStart(2, "0")}` : busy ? busyLabel : label}
  </button>;
}
