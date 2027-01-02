// App shell. The topbar hamburger has two jobs:
//   desktop (≥768px) — toggles the sidebar between expanded (icon + text)
//                      and collapsed (icon-only rail); choice is persisted
//   mobile  (<768px) — opens the sidebar as an overlay drawer
import { Outlet, useLocation } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import Sidebar from "./Sidebar";
import PageTitle from "./PageTitle";
import Topbar from "./Topbar";
import { activityPages } from "../lib/pages";
import { readPreference } from "../lib/preferences";

const COLLAPSE_KEY = "openid-connect-server-sidebar";

const TITLES: Record<string, string> = {
  "/": "Overview",
  "/clients": "Clients",
  "/clients/new": "Add a client",
  "/clients/initial-access-tokens": "Initial access tokens",
  "/resources": "API resources",
  "/keys": "Keys",
  "/users": "Users",
  "/users/new": "Add a user",
  "/audit": "Audit log",
  "/metadata": "Server metadata",
  "/settings": "Settings",
  "/profile": "My profile",
  "/sessions": "Your sessions",
  ...Object.fromEntries(activityPages.map(({ to, label }) => [to, label])),
};

/** The heading of a page, or nothing where the page shows its own. */
function titleOf(path: string): string | undefined {
  return TITLES[path.replace(/\/$/, "") || "/"];
}

export default function Layout() {
  const [collapsed, setCollapsed] = useState(
    () => readPreference(COLLAPSE_KEY) === "collapsed",
  );
  const [drawerOpen, setDrawerOpen] = useState(false);
  const { pathname } = useLocation();

  const title = titleOf(pathname);

  // Close the mobile drawer whenever navigation happens.
  useEffect(() => {
    setDrawerOpen(false);
  }, [pathname]);

  const toggleSidebar = () => {
    if (window.matchMedia("(max-width: 767px)").matches) {
      setDrawerOpen((open) => !open);
    } else {
      setCollapsed((value) => {
        localStorage.setItem(COLLAPSE_KEY, value ? "expanded" : "collapsed");
        return !value;
      });
    }
  };

  return (
    <div className="min-h-screen">
      <Sidebar collapsed={collapsed} open={drawerOpen} onClose={() => setDrawerOpen(false)} />
      {drawerOpen ? (
        <div
          className="fixed inset-0 z-35 bg-scrim md:hidden"
          onClick={() => setDrawerOpen(false)}
          aria-hidden="true"
        />
      ) : null}
      <div
        className={`flex min-h-screen flex-col transition-[margin] duration-200 ${
          collapsed ? "md:ml-[72px]" : "md:ml-[250px]"
        }`}
      >
        <Topbar onMenu={toggleSidebar} />
        <main className="mx-auto flex w-full max-w-[1360px] flex-1 flex-col gap-5 p-4 md:p-7">
          {title && <PageTitle>{title}</PageTitle>}
          <Outlet />
        </main>
      </div>
    </div>
  );
}
