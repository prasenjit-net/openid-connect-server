import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { useDebounced } from "../hooks/useDebounced";
import { IconKey, IconPlus } from "../icons";
import { api } from "../lib/api";
import { adminPages, ownPages, type NavPage } from "../lib/pages";
import Seal from "./Seal";

interface Found { key: string; group: string; icon: ReactNode; label: string; hint?: string; go: () => void }

const SHOWN = 5;

/** Finds pages, clients and people from anywhere. For administrators only. */
export default function CommandPalette({ onClose }: { onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const navigate = useNavigate();
  const list = useId();
  const [text, setText] = useState("");
  const [at, setAt] = useState(0);
  const typed = text.trim().toLowerCase();
  const q = useDebounced(text.trim());
  useEffect(() => {
    const element = dialog.current;
    // A click on the backdrop lands on the dialog itself. Escape works too, without help.
    const outside = (event: MouseEvent) => { if (event.target === element) element?.close(); };
    element?.showModal();
    element?.addEventListener("click", outside);
    return () => { element?.removeEventListener("click", outside); element?.close(); };
  }, []);

  const clients = useQuery({ queryKey: ["find", "clients", q], queryFn: ({ signal }) => api.clients({ q, page: 1 }, signal), enabled: q !== "" });
  const users = useQuery({ queryKey: ["find", "users", q], queryFn: ({ signal }) => api.users({ q, role: "", status: "", page: 1 }, signal), enabled: q !== "" });

  const go = (to: () => Promise<void>) => () => { onClose(); void to(); };
  const page = ({ to, label, icon: Icon }: NavPage, hint?: string): Found => ({ key: to, group: "Pages", icon: <Icon size={20} />, label, hint, go: go(() => navigate({ to })) });
  // The pages of a menu also match its name, and wait until something is typed.
  const pages: Found[] = [...adminPages, ...ownPages].flatMap((entry) => "pages" in entry ? (typed ? entry.pages.map((child) => page(child, entry.label)) : []) : [page(entry)]);
  const actions: Found[] = [
    { key: "add-client", group: "Pages", icon: <IconPlus size={20} />, label: "Add client", go: go(() => navigate({ to: "/clients/new" })) },
    { key: "add-user", group: "Pages", icon: <IconPlus size={20} />, label: "Add user", go: go(() => navigate({ to: "/users/new" })) },
    { key: "initial-tokens", group: "Pages", icon: <IconKey size={20} />, label: "Initial access tokens", go: go(() => navigate({ to: "/clients/initial-access-tokens" })) },
  ];
  const found: Found[] = [...pages, ...actions].filter(({ label, hint = "" }) => `${hint} ${label}`.toLowerCase().includes(typed));
  if (typed && q) {
    for (const client of clients.data?.clients.slice(0, SHOWN) ?? []) {
      const name = client.client_name || "Unnamed client";
      found.push({ key: `client-${client.client_id}`, group: "Clients", icon: <Seal id={client.client_id} name={name} size={28} />, label: name, hint: client.client_id, go: go(() => navigate({ to: "/clients/$clientId", params: { clientId: client.client_id } })) });
    }
    for (const user of users.data?.users.slice(0, SHOWN) ?? [])
      found.push({ key: `user-${user.id}`, group: "People", icon: <Seal id={user.id} name={user.name} kind="person" size={28} />, label: user.name, hint: user.email, go: go(() => navigate({ to: "/users/$userId", params: { userId: user.id } })) });
  }
  const current = Math.min(at, found.length - 1);
  const searching = typed !== "" && (q !== text.trim() || clients.isFetching || users.isFetching);
  const failed = clients.isError || users.isError;

  const move = (event: KeyboardEvent) => {
    if (event.nativeEvent.isComposing) return;
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      if (found.length) setAt((current + (event.key === "ArrowDown" ? 1 : -1) + found.length) % found.length);
    } else if (event.key === "Enter") { event.preventDefault(); found[current]?.go(); }
  };
  return <dialog ref={dialog} className="modal mt-[12vh] max-w-xl p-0 sm:p-0" aria-label="Find anything" onClose={onClose}>
    <div className="flex max-h-[70dvh] flex-col">
      <input className="w-full border-b border-line bg-transparent px-5 py-4 text-lg outline-none placeholder:text-ink-faint" role="combobox" aria-expanded="true" aria-controls={list} aria-activedescendant={found[current] ? `${list}-${current}` : undefined} aria-label="Find a client, person or page" placeholder="Find a client, person or page" autoFocus autoComplete="off" spellCheck={false} maxLength={254} value={text} onChange={(event) => { setText(event.target.value); setAt(0); }} onKeyDown={move} />
      <ul id={list} role="listbox" aria-label="Results" className="overflow-y-auto p-2">
        {found.map((item, i) => <li key={item.key} role="presentation">
          {item.group !== found[i - 1]?.group && <p className="px-3 pt-3 pb-1 text-xs font-semibold text-ink-faint" aria-hidden="true">{item.group}</p>}
          <button type="button" tabIndex={-1} id={`${list}-${i}`} role="option" aria-selected={i === current} ref={(element) => { if (i === current) element?.scrollIntoView?.({ block: "nearest" }); }} className={`flex w-full cursor-pointer items-center gap-3 rounded-[10px] px-3 py-2 text-left ${i === current ? "bg-field" : ""}`} onMouseMove={() => setAt(i)} onClick={item.go}>
            <span className="flex w-7 shrink-0 justify-center text-ink-muted">{item.icon}</span>
            <span className="min-w-0"><span className="block truncate font-semibold">{item.label}</span>{item.hint && <span className="block truncate text-sm text-ink-muted">{item.hint}</span>}</span>
          </button>
        </li>)}
      </ul>
      <p role="status" className={`px-5 text-sm text-ink-muted ${searching || failed || !found.length ? "pb-4" : ""}`}>{failed ? "Unable to search clients and people." : searching ? "Searching…" : found.length ? "" : `Nothing matches “${text.trim()}”.`}</p>
    </div>
  </dialog>;
}
