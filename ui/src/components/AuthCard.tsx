import type { ReactNode } from "react";
import { useConfig } from "../context/ConfigContext";
import Logo from "./Logo";
import ThemeToggle from "./ThemeToggle";

/** The centred card shared by the signed-out account pages. */
export default function AuthCard({ title, children }: { title: string; children: ReactNode }) {
  const { ui } = useConfig();
  return <div className="flex min-h-screen flex-col items-center justify-center px-4 py-10">
    <div className="absolute right-4 top-4"><ThemeToggle /></div>
    <section className="card w-full max-w-[420px] p-8">
      <Logo size={44} />
      <h1 className="mt-5 text-xl font-semibold">{title}</h1>
      <p className="mb-6 mt-1 text-sm text-ink-muted">{ui.appName}</p>
      {children}
    </section>
  </div>;
}
