import type { ReactNode } from "react";
import { useConfig } from "../context/ConfigContext";
import CoverArt from "./CoverArt";
import ThemeToggle from "./ThemeToggle";

export interface Cover {
  /** The small line above the name. */
  lead: string;
  /** The app the page is about. The server itself when absent. */
  app?: { id: string; name: string };
  note?: ReactNode;
  broken?: boolean;
  /** Turns the artwork, to show progress. */
  turn?: number;
}

/** The page shared by every screen outside the console: a petrol cover beside, or on phones above, the task. */
export default function AuthLayout({ cover, children }: { cover: Cover; children: ReactNode }) {
  const { ui } = useConfig();
  const { app } = cover;
  return <div className="grid min-h-dvh grid-rows-[auto_1fr] bg-surface lg:grid-cols-[46fr_54fr] lg:grid-rows-1">
    <aside className="relative isolate flex min-h-40 items-end overflow-hidden bg-petrol text-on-petrol lg:sticky lg:top-0 lg:h-dvh">
      <div className="absolute top-1/2 -right-22 -z-10 size-72 -translate-y-1/2 transition-[rotate] duration-700 lg:top-[42%] lg:right-auto lg:left-1/2 lg:size-[min(48vw,94vh)] lg:-translate-x-1/2" style={cover.turn ? { rotate: `${cover.turn}deg` } : undefined}>
        <CoverArt className="size-full" id={app?.id} name={app?.name} broken={cover.broken} />
      </div>
      <div aria-hidden="true" className="absolute inset-0 -z-10 bg-linear-to-r from-petrol from-45% to-transparent to-75% lg:hidden" />
      <div className="w-full max-w-[62%] px-5 py-5 lg:max-w-none lg:bg-linear-to-t lg:from-petrol lg:from-45% lg:px-10 lg:pt-28 lg:pb-9">
        <p className="text-sm text-on-petrol-muted lg:text-base">{cover.lead}</p>
        <p className="my-0.5 line-clamp-3 text-2xl leading-tight font-extrabold tracking-tight [overflow-wrap:anywhere] lg:my-1.5 lg:text-[2.6rem] lg:leading-[1.08]">{app?.name ?? ui.appName}</p>
        {cover.note && <p className="text-sm text-on-petrol-muted [overflow-wrap:anywhere] max-lg:hidden lg:text-base">{cover.note}</p>}
      </div>
    </aside>
    <main className="relative flex flex-col px-5 pt-8 pb-10 sm:px-10 lg:justify-center lg:py-16">
      <div className="absolute top-3 right-3"><ThemeToggle /></div>
      <div className="mx-auto w-full max-w-[440px] min-w-0">{children}</div>
    </main>
  </div>;
}

/** The heading of a page in AuthLayout, with an optional explanation. */
export function AuthTitle({ children, hint }: { children: ReactNode; hint?: ReactNode }) {
  return <header className="mb-6 pr-8">
    <h1 className="line-clamp-4 text-[1.7rem] leading-tight font-extrabold tracking-tight text-balance [overflow-wrap:anywhere]">{children}</h1>
    {hint && <p className="mt-2.5 leading-relaxed text-ink-muted">{hint}</p>}
  </header>;
}

export function FormError({ children }: { children: ReactNode }) {
  return children ? <p role="alert" className="rounded-[10px] bg-err-soft px-3.5 py-3 text-sm leading-relaxed break-words text-err">{children}</p> : null;
}
