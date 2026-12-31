export default function Pager({ page, pages, total, noun, busy, onPage }: { page: number; pages: number; total: number; noun: [one: string, many: string]; busy: boolean; onPage: (page: number) => void }) {
  return <div className="flex flex-wrap items-center justify-between gap-3 text-sm text-ink-muted">
    <span>{total} {noun[total === 1 ? 0 : 1]} · Page {page} of {Math.max(pages, page)}</span>
    <div className="flex gap-2">
      <button type="button" className="btn btn-secondary btn-sm" disabled={busy || page <= 1} onClick={() => onPage(page - 1)}>Previous</button>
      <button type="button" className="btn btn-secondary btn-sm" disabled={busy || page >= pages} onClick={() => onPage(page + 1)}>Next</button>
    </div>
  </div>;
}
