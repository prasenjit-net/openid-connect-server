import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { api } from "../lib/api";
import AccessLine from "./AccessLine";

/** The apps that have access for a person, or who has access through an app. Each line leads to the details. */
export default function AccessCard({ about, id }: { about: "person" | "app"; id: string }) {
  // An ID finds exactly this person or app.
  const { data, error, isPending } = useQuery({ queryKey: ["activity", "access", { q: id }], queryFn: ({ signal }) => api.access({ q: id }, signal), refetchInterval: 15_000 });
  const person = about === "person";
  return <section className="card min-w-0" aria-labelledby="access-now">
    <h2 id="access-now" className="mb-3 font-semibold">{person ? "Has access to" : "Who has access"}</h2>
    {isPending && <p role="status" className="text-ink-muted">Loading access…</p>}
    {error && <p role="alert" className="text-err">{error.message}</p>}
    {data?.total === 0 && <p className="text-ink-muted">{person ? "No app has access for them now." : "Nobody has access through this app now."}</p>}
    {!!data?.total && <ul>{data.access.map((access) => <li key={access.id} className="border-t border-line">
      <Link to="/activity/access" search={{ q: id, id: access.id }} className="flex items-center gap-3 py-2.5 hover:bg-surface-2"><AccessLine access={access} about={about} /></Link>
    </li>)}</ul>}
    {data && <Link to="/activity/access" search={{ q: id, show: "all" }} className="link mt-3 inline-block text-sm">{data.total > data.access.length ? `All ${data.total}, and access that has ended` : "Access that has ended"}</Link>}
  </section>;
}
