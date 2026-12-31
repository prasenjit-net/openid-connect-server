import type { ReactNode } from "react";

/** A labelled value in the details of a list entry. Goes into a `dl`. */
export default function Detail({ label, children }: { label: string; children: ReactNode }) {
  return <div className="grid gap-x-6 border-t border-line py-2 sm:grid-cols-[11rem_minmax(0,1fr)]"><dt className="font-semibold">{label}</dt><dd className="min-w-0 [overflow-wrap:anywhere]">{children}</dd></div>;
}
