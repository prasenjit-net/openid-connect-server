import { Link } from "@tanstack/react-router";
import { Fragment, useState } from "react";
import { IconChevronRight } from "../icons";
import { activityDate, recordNames, type ActivityRecord } from "../lib/activity";
import Badge from "./Badge";
import Detail from "./Detail";
import SessionEnd from "./SessionEnd";

const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);
const tones: Record<string, "ok" | "err"> = { active: "ok", revoked: "err" };

/** Records of any kind. Each opens to show what it came from, what it led to, and what does not fit in a row. `asked` is the ID of the one that is open at first. */
export default function ActivityTable({ records, asked, onRevoke, busy }: { records: ActivityRecord[]; asked: string; onRevoke: (record: ActivityRecord) => void; busy: boolean }) {
  const [open, setOpen] = useState<string | undefined>(asked);
  return <div className="min-w-0 max-w-full overflow-x-auto rounded-lg border border-line" aria-busy={busy}>
    <table className="w-full min-w-[880px] table-fixed text-left text-sm">
      <thead className="bg-surface-2 text-ink-muted"><tr>{["Record", "Client / user", "Status", "Scopes", "Created / expires", "Action"].map((label) => <th key={label} className="px-4 py-3 font-medium">{label}</th>)}</tr></thead>
      <tbody>
        {records.map((record) => <Fragment key={record.id}>
          <tr className="border-t border-line align-top">
            <td className="px-4 py-3"><button type="button" aria-expanded={open === record.id} onClick={() => setOpen(open === record.id ? undefined : record.id)} className="flex cursor-pointer items-start gap-1.5 text-left font-medium hover:underline"><IconChevronRight size={16} className={`mt-0.5 shrink-0 ${open === record.id ? "rotate-90" : ""}`} />{capital(recordNames[record.kind])}</button></td>
            <td className="px-4 py-3 [overflow-wrap:anywhere]"><Link to="/clients/$clientId" params={{ clientId: record.clientId }} className="link">{record.clientName || record.clientId}</Link><div className="mt-1 text-xs text-ink-muted">{record.userId ? <Link to="/users/$userId" params={{ userId: record.userId }} className="hover:underline">{record.userEmail || record.userName || record.userId}</Link> : record.subjectKind === "client" ? "Machine client" : "Awaiting sign-in"}</div></td>
            <td className="px-4 py-3"><Badge tone={tones[record.status]}>{record.status}</Badge>{record.reason && <div className="mt-1 text-xs text-ink-muted"><SessionEnd reason={record.reason} by={record.endedBy} /></div>}</td>
            <td className="px-4 py-3 text-xs break-words text-ink-muted">{record.scopes?.join(", ") || "—"}</td>
            <td className="px-4 py-3 text-xs"><div>{activityDate(record.createdAt)}</div>{!!record.renewed && <div className="mt-1 text-ink-muted">Renewed {record.renewed} {record.renewed === 1 ? "time" : "times"}, last {activityDate(record.renewedAt)}</div>}<div className="mt-1 text-ink-muted">{record.endedAt ? `Ended: ${activityDate(record.endedAt)}` : `Expires: ${activityDate(record.expiresAt)}`}</div></td>
            <td className="px-4 py-3">{record.canRevoke ? <button type="button" className="btn btn-danger btn-sm" disabled={busy} onClick={() => onRevoke(record)}>Revoke</button> : <span className="text-ink-muted">—</span>}</td>
          </tr>
          {open === record.id && <tr><td colSpan={6} className="px-4 pb-4 sm:pl-10"><div className="sticky left-4 max-w-[calc(100vw-4rem)]"><Details record={record} /></div></td></tr>}
        </Fragment>)}
        {records.length === 0 && <tr><td colSpan={6} className="py-10 text-center text-ink-muted">No records match.</td></tr>}
      </tbody>
    </table>
  </div>;
}

function Details({ record }: { record: ActivityRecord }) {
  const { cameFrom = [], ledTo, sessionId } = record;
  return <dl className="text-ink-muted">
    <Detail label="Came from">{cameFrom.length ? <span className="flex flex-wrap gap-x-4">{cameFrom.map(({ kind, id }) => <Link key={id} to="/activity/records" search={{ q: id }} className="link">{capital(recordNames[kind])}</Link>)}</span> : "No other record that is still here"}</Detail>
    {!!ledTo && <Detail label="Led to"><Link to="/activity/records" search={{ q: record.id }} className="link">{ledTo} {ledTo === 1 ? "record" : "records"}</Link></Detail>}
    {sessionId && <Detail label="Browser session"><Link to="/activity/sessions" search={{ q: sessionId }} className="link">View session</Link></Detail>}
    {record.grantType && <Detail label="Grant type">{record.grantType}</Detail>}
    {record.audience && <Detail label="Audience">{record.audience}</Detail>}
    {record.idleExpiry && <Detail label="Expires if not used">{activityDate(record.idleExpiry)}</Detail>}
    {record.absoluteExpiry && <Detail label="Expires at the latest">{activityDate(record.absoluteExpiry)}</Detail>}
    {record.idTokenExpiresAt && <Detail label="ID token">Expires {activityDate(record.idTokenExpiresAt)}. A signed ID token cannot be revoked.</Detail>}
    <Detail label="Record ID"><span className="font-mono text-xs">{record.id}</span></Detail>
  </dl>;
}
