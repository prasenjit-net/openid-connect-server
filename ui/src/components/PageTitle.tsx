import type { ReactNode } from "react";

export default function PageTitle({ children }: { children: ReactNode }) {
  return <h1 className="text-[1.75rem] leading-tight font-extrabold tracking-tight [overflow-wrap:anywhere]">{children}</h1>;
}
