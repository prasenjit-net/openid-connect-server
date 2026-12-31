import { Link } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { useAuth } from "../context/AuthContext";
import { useToast } from "../context/ToastContext";
import { IconMenu, IconSearch } from "../icons";
import CommandPalette from "./CommandPalette";
import Seal from "./Seal";
import ThemeToggle from "./ThemeToggle";

const onMac = /mac|iphone|ipad/i.test(navigator.userAgent);

export default function Topbar({ onMenu }: { onMenu: () => void }) {
  const { user, logout } = useAuth();
  const { notifyError } = useToast();
  const [busy, setBusy] = useState(false);
  const [finding, setFinding] = useState(false);
  const admin = user?.role === "admin";
  useEffect(() => {
    if (!admin) return;
    const open = (event: KeyboardEvent) => {
      if ((onMac ? event.metaKey : event.ctrlKey) && !event.shiftKey && !event.altKey && event.key.toLowerCase() === "k") { event.preventDefault(); setFinding(true); }
    };
    window.addEventListener("keydown", open);
    return () => window.removeEventListener("keydown", open);
  }, [admin]);
  const signOut = async () => { if (busy) return; setBusy(true); try { await logout(); } catch (error) { notifyError(error); } finally { setBusy(false); } };
  return (
    <header className="sticky top-0 z-30 flex h-[60px] items-center gap-2 border-b border-line bg-surface px-3 sm:gap-3 md:px-6">
      <button className="icon-btn" onClick={onMenu} aria-label="Toggle sidebar">
        <IconMenu size={20} />
      </button>
      {admin && <button type="button" className="flex h-10 max-w-[420px] min-w-0 flex-1 cursor-pointer items-center gap-2.5 rounded-[10px] bg-surface-2 px-3 text-left text-[0.95rem] text-ink-muted hover:text-ink" aria-haspopup="dialog" onClick={() => setFinding(true)}>
        <IconSearch size={18} className="shrink-0" /><span className="truncate">Find anything</span>
        <kbd className="ml-auto hidden font-sans text-xs font-semibold sm:inline" aria-hidden="true">{onMac ? "⌘K" : "Ctrl K"}</kbd>
      </button>}
      {finding && <CommandPalette onClose={() => setFinding(false)} />}
      <div className="ml-auto flex items-center gap-2">
        <ThemeToggle />
        {user && <Link to="/profile" className="flex items-center gap-2 rounded-full text-sm font-semibold text-ink-muted hover:text-ink" title={`${user.name}, ${user.email}`}>
          <Seal id={user.id} name={user.name} kind="person" size={32} />
          <span className="hidden max-w-[160px] truncate lg:block">{user.name}</span>
          <span className="sr-only lg:hidden">{user.name}</span>
        </Link>}
        <button className="btn btn-secondary btn-sm" disabled={busy} onClick={() => void signOut()}>{busy ? "Signing out…" : "Sign out"}</button>
      </div>
    </header>
  );
}
