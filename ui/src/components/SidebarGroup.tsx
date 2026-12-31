import { Link, useLocation } from "@tanstack/react-router";
import { useEffect, useId, useRef, useState } from "react";
import { IconChevronRight } from "../icons";
import type { NavGroup } from "../lib/pages";
import { ITEM, ITEM_ACTIVE, ITEM_IDLE } from "./sidebarStyles";

/** A menu in the sidebar. It folds in place, or opens beside the icon-only rail. */
export default function SidebarGroup({ group, rail }: { group: NavGroup; rail: boolean }) {
  const { id, label, icon: Icon, under, pages } = group;
  const { pathname } = useLocation();
  const list = useId();
  const root = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const storageKey = `openid-connect-server-menu-${id}`;
  const inside = pathname.startsWith(under);

  const [unfolded, setUnfolded] = useState(() => {
    const saved = localStorage.getItem(storageKey);
    return saved ? saved === "open" : inside;
  });
  // Arriving from elsewhere shows where you are. Folding it again is up to you.
  const [wasInside, setWasInside] = useState(inside);
  if (inside !== wasInside) {
    setWasInside(inside);
    if (inside) setUnfolded(true);
  }

  // The top of the menu beside the rail, while it is open.
  const [beside, setBeside] = useState<number | null>(null);
  const [at, setAt] = useState(pathname);
  if (at !== pathname || (!rail && beside !== null)) {
    setAt(pathname);
    setBeside(null);
  }
  const floating = rail && beside !== null;
  useEffect(() => {
    if (!floating) return;
    const outside = (event: Event) => { if (!root.current?.contains(event.target as Node)) setBeside(null); };
    const escape = (event: KeyboardEvent) => { if (event.key === "Escape") { setBeside(null); button.current?.focus(); } };
    document.addEventListener("pointerdown", outside);
    document.addEventListener("focusin", outside);
    document.addEventListener("keydown", escape);
    return () => {
      document.removeEventListener("pointerdown", outside);
      document.removeEventListener("focusin", outside);
      document.removeEventListener("keydown", escape);
    };
  }, [floating]);

  const open = rail ? floating : unfolded;
  const toggle = () => {
    if (rail) { setBeside(open ? null : button.current!.getBoundingClientRect().top); return; }
    setUnfolded(!open);
    localStorage.setItem(storageKey, open ? "closed" : "open");
  };

  return (
    <div ref={root}>
      <button ref={button} type="button" aria-expanded={open} aria-controls={list} aria-label={label} title={rail ? label : undefined} onClick={toggle} className={`${ITEM} w-full cursor-pointer text-left ${rail ? "justify-center px-0" : ""} ${inside && (rail || !open) ? ITEM_ACTIVE : inside ? "text-on-petrol hover:bg-petrol-strong/60" : ITEM_IDLE}`}>
        <Icon size={20} className={`shrink-0 ${inside ? "text-(--engrave-1)" : ""}`} />
        {!rail && <><span className="flex-1">{label}</span><IconChevronRight size={16} className={`shrink-0 transition-transform motion-reduce:transition-none ${open ? "rotate-90" : ""}`} /></>}
      </button>
      <ul
        id={list}
        hidden={!open}
        aria-label={label}
        className={rail
          ? "fixed left-[76px] z-10 max-h-[calc(100dvh-1rem)] w-60 overflow-y-auto rounded-xl border border-petrol-strong bg-petrol p-2 shadow-2xl"
          : "my-1 ml-[1.35rem] border-l border-petrol-strong pl-2.5"}
        // Level with the icon, or higher if the pages, 2.25rem each, would not fit below it.
        style={floating ? { top: `max(0.5rem, min(${beside}px, 100dvh - ${pages.length * 2.25 + 2}rem))` } : undefined}
      >
        {pages.map(({ to, label: page }) => {
          const active = pathname === to;
          return <li key={to}>
            <Link to={to} aria-current={active ? "page" : undefined} className={`flex min-h-9 items-center rounded-lg px-3 py-1.5 text-sm font-medium transition-colors ${active ? ITEM_ACTIVE : ITEM_IDLE}`}>{page}</Link>
          </li>;
        })}
      </ul>
    </div>
  );
}
