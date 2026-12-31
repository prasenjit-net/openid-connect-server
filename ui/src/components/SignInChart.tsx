import type { SignInHistory } from "../lib/activity";
import { formatNumber } from "../lib/format";

const hour = (from: number, i: number) => new Date(from + i * 3_600_000).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });

/** Sign-ins for each of the last 24 hours, the refused ones on top. */
export default function SignInChart({ history }: { history: SignInHistory }) {
  const { succeeded, failed } = history;
  const from = new Date(history.from).getTime();
  const total = (counts: number[]) => counts.reduce((sum, count) => sum + count, 0);
  const top = Math.max(1, ...succeeded.map((count, i) => count + failed[i]));
  const worst = failed.indexOf(Math.max(...failed));
  const summary = `Sign-ins in the last 24 hours: ${total(succeeded)} succeeded and ${total(failed)} were refused.${failed[worst] ? ` Most refusals, ${failed[worst]}, came in the hour from ${hour(from, worst)}.` : ""}`;
  const height = (count: number) => ({ height: `${(count / top) * 100}%` });
  return <figure className="flex min-w-0 flex-col" role="img" aria-label={summary}>
    <div className="relative flex h-52 items-end gap-[3px] border-b border-line-strong pt-6 sm:gap-1.5">
      <span className="absolute top-0 left-0 text-xs text-ink-muted tabular-nums">{formatNumber(top)} in an hour</span>
      {succeeded.map((count, i) => <div key={i} className="group flex h-full flex-1 flex-col justify-end" title={`${hour(from, i)}: ${count} succeeded, ${failed[i]} refused`}>
        <div className="min-h-0 rounded-t-[3px] bg-chart-2 group-hover:opacity-80" style={height(failed[i])} />
        <div className={`min-h-0 bg-chart-1 group-hover:opacity-80 ${failed[i] ? "mt-px" : "rounded-t-[3px]"}`} style={height(count)} />
      </div>)}
    </div>
    <div className="mt-1.5 flex justify-between text-xs text-ink-muted tabular-nums"><span>{hour(from, 0)}</span><span>{hour(from, 8)}</span><span>{hour(from, 16)}</span><span>Now</span></div>
    <figcaption className="mt-3 flex gap-5 text-sm text-ink-muted">
      {([["bg-chart-1", "Succeeded"], ["bg-chart-2", "Refused"]] as const).map(([colour, label]) => <span key={label} className="flex items-center gap-2"><i className={`size-2.5 rounded-[3px] ${colour}`} />{label}</span>)}
    </figcaption>
  </figure>;
}
