import type { ReactNode } from "react";

/** The head of a page about one app or person: its seal, its name and what to do with it. */
export default function Banner({ seal, title, children, actions, foot }: { seal: ReactNode; title: string; children: ReactNode; actions?: ReactNode; foot?: ReactNode }) {
  return <section className="overflow-hidden rounded-2xl bg-field px-5 py-6 sm:px-8 sm:py-7">
    <div className="flex flex-wrap items-center gap-x-7 gap-y-4">
      {seal}
      <div className="min-w-0 flex-1 basis-64">
        <h1 className="mb-2 text-[2rem] leading-[1.1] font-extrabold tracking-tight [overflow-wrap:anywhere]">{title}</h1>
        {children}
      </div>
      {actions && <div className="flex flex-wrap gap-2">{actions}</div>}
    </div>
    {foot}
  </section>;
}
