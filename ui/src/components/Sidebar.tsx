import { Link, useLocation } from "@tanstack/react-router";
import { useAuth } from "../context/AuthContext";
import { useConfig } from "../context/ConfigContext";
import { IconExternal, IconX } from "../icons";
import { adminPages, ownPages, type NavPage } from "../lib/pages";
import CoverArt from "./CoverArt";
import Logo from "./Logo";

interface SidebarProps {
  /** Desktop: icon-only rail when true, icon + text when false. */
  collapsed: boolean;
  /** Mobile: overlay drawer visibility. */
  open: boolean;
  onClose: () => void;
}

const ITEM = "group flex items-center gap-3 rounded-[10px] px-3 py-2.5 text-[0.95rem] font-semibold transition-colors";
const IDLE = "text-on-petrol-muted hover:bg-petrol-strong/60 hover:text-on-petrol";

export default function Sidebar({ collapsed, open, onClose }: SidebarProps) {
  const config = useConfig();
  const { user } = useAuth();
  const { pathname } = useLocation();

  // On mobile the drawer always shows labels; `md:hidden` only kicks in
  // for the collapsed desktop rail.
  const labelCls = collapsed ? "md:hidden" : "";
  const railCls = collapsed ? "md:justify-center md:px-0" : "";
  const item = ({ to, label, icon: Icon, under }: NavPage) => {
    const active = pathname === to || (under !== undefined && pathname.startsWith(under));
    return <Link key={to} to={to} title={collapsed ? label : undefined} aria-current={active ? "page" : undefined} className={`${ITEM} ${railCls} ${active ? "bg-petrol-strong text-on-petrol" : IDLE}`}>
      <Icon size={20} className={`shrink-0 ${active ? "text-(--engrave-1)" : ""}`} />
      <span className={labelCls}>{label}</span>
    </Link>;
  };

  return (
    <aside
      className={[
        "fixed inset-y-0 left-0 z-40 isolate flex w-[260px] flex-col overflow-hidden bg-petrol text-on-petrol",
        "transition-[width,transform] duration-200",
        collapsed ? "md:w-[72px]" : "md:w-[250px]",
        open ? "max-md:translate-x-0 max-md:shadow-2xl" : "max-md:-translate-x-full",
      ].join(" ")}
    >
      <CoverArt keyhole={false} className={`absolute -bottom-32 -left-16 -z-10 size-96 opacity-45 mask-b-from-60% mask-b-to-85% ${labelCls}`} />
      <div className={`flex min-h-[64px] items-center gap-3 px-4 py-3 ${collapsed ? "md:justify-center md:px-1" : ""}`}>
        <Logo size={34} />
        <strong className={`min-w-0 truncate text-[1.02rem] ${labelCls}`} title={config.ui.tagline}>{config.ui.appName}</strong>
        <button className="icon-btn ml-auto text-on-petrol-muted hover:bg-petrol-strong hover:text-on-petrol md:hidden" onClick={onClose} aria-label="Close menu">
          <IconX size={18} />
        </button>
      </div>

      <nav className="flex flex-1 flex-col gap-0.5 overflow-y-auto p-2.5">
        {user?.role === "admin" && <>{adminPages.map(item)}<hr className="mx-3 my-2.5 border-petrol-strong" /></>}
        {ownPages.map(item)}
      </nav>

      <div className="flex items-center gap-2 px-2.5 pb-3">
        {config.ui.repoUrl ? (
          <a className={`${ITEM} ${IDLE} py-2 text-sm ${railCls} ${collapsed ? "md:w-full" : ""}`} href={config.ui.repoUrl} target="_blank" rel="noreferrer" title={collapsed ? "Repository" : undefined}>
            <IconExternal size={18} className="shrink-0" />
            <span className={labelCls}>Repository</span>
          </a>
        ) : null}
        <span className={`ml-auto truncate px-2 font-mono text-xs text-on-petrol-muted ${labelCls}`}>v{config.version}</span>
      </div>
    </aside>
  );
}
