import { accessSummary, app, what, who } from "../lib/access";
import type { Access } from "../lib/activity";
import { timeAgo } from "../lib/format";
import Seal from "./Seal";

/** One line about access: who has it, to what, how, and since when. In a list about one person or app, that one goes without saying. */
export default function AccessLine({ access, about }: { access: Access; about?: "person" | "app" }) {
  const person = about === "app" && !access.audience;
  return <>
    {person ? <Seal id={access.userId!} name={who(access)} kind="person" size={36} /> : <Seal id={access.clientId} name={app(access)} size={36} />}
    <span className="min-w-0 flex-1">
      <span className="block truncate font-semibold">{person || !about ? who(access) : what(access)}</span>
      {!about && <span className="block truncate text-sm text-ink-muted">{what(access)}</span>}
      <span className="block truncate text-sm text-ink-muted">{accessSummary(access)}</span>
    </span>
    {access.lastAt && <span className="text-sm whitespace-nowrap text-ink-muted">{timeAgo(new Date(access.lastAt).getTime())}</span>}
  </>;
}
