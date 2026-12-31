import SessionsPage from "./pages/Sessions";
import { sessionKinds } from "./lib/sessions";
import InitialAccessTokensPage from "./pages/InitialAccessTokens";
import AccessPage from "./pages/Access";
import ActivityPage from "./pages/Activity";
import AuditLogPage from "./pages/AuditLog";
import { activityKinds } from "./lib/activity";
import { createRootRoute, createRoute, createRouter, Outlet, redirect, useSearch } from "@tanstack/react-router";
import { AdminGuard, AuthGuard } from "./components/AuthGuard";
import ConfirmAccountPage from "./pages/ConfirmAccount";
import CreateAccountPage from "./pages/CreateAccount";
import DashboardPage from "./pages/Dashboard";
import ForgotPasswordPage from "./pages/ForgotPassword";
import LoginPage from "./pages/Login";
import OIDCContinuePage from "./pages/OIDCContinue";
import { safeRedirect } from "./lib/navigation";
import NotFoundPage from "./pages/NotFound";
import ProfilePage from "./pages/Profile";
import ResetPasswordPage from "./pages/ResetPassword";
import ServerMetadataPage from "./pages/ServerMetadata";
import SettingsPage from "./pages/Settings";
import UsersPage from "./pages/Users";

import { UserSearchProvider } from "./context/UserSearchContext";
import UserDetailPage from "./pages/UserDetail";
import UserCreatePage from "./pages/UserCreate";

import { ClientSearchProvider } from "./context/ClientSearchContext";
import ClientsPage from "./pages/Clients";
import ClientCreatePage from "./pages/ClientCreate";
import ClientDetailPage from "./pages/ClientDetail";
import { clientTabs, type ClientTab } from "./lib/clients";

const rootRoute = createRootRoute({ component: Outlet });
const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/login",
  validateSearch: (search: Record<string, unknown>) => ({ redirect: safeRedirect(search.redirect) }),
  component: LoginPage,
});
// Setup replaces the whole app while it is needed; see App. Later, its address is just an old bookmark.
const setupRoute = createRoute({ getParentRoute: () => rootRoute, path: "/setup", beforeLoad: () => { throw redirect({ to: "/login", search: { redirect: "/" }, replace: true }); } });
const forgotPasswordRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/forgot-password",
  validateSearch: (search: Record<string, unknown>) => ({ redirect: safeRedirect(search.redirect) }),
  component: ForgotPasswordPage,
});
const createAccountRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/create-account",
  validateSearch: (search: Record<string, unknown>) => ({ redirect: safeRedirect(search.redirect) }),
  component: CreateAccountPage,
});
const confirmAccountRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/confirm-account",
  validateSearch: (search: Record<string, unknown>) => ({ redirect: safeRedirect(search.redirect) }),
  component: ConfirmAccountPage,
});
const resetPasswordRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/reset-password",
  validateSearch: (search: Record<string, unknown>) => ({ redirect: safeRedirect(search.redirect) }),
  component: ResetPasswordPage,
});
// A sibling of loginRoute, not nested under protectedRoute: AuthGuard renders
// the full admin console Layout, which a third-party consent screen must
// never show. This page manages its own authentication check instead.
const oidcContinueRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/oidc/continue",
  validateSearch: (search: Record<string, unknown>) => ({ tx: typeof search.tx === "string" ? search.tx : "" }),
  component: OIDCContinuePage,
});
const protectedRoute = createRoute({ getParentRoute: () => rootRoute, id: "authenticated", component: AuthGuard, notFoundComponent: NotFoundPage });
const dashboardRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/", component: DashboardPage });
const dashboardAlias = createRoute({ getParentRoute: () => protectedRoute, path: "/dashboard", beforeLoad: () => { throw redirect({ to: "/", replace: true }); } });
const metadataRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/metadata", component: () => <AdminGuard><ServerMetadataPage /></AdminGuard> });
const auditRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/audit", component: () => <AdminGuard><AuditLogPage /></AdminGuard> });
const settingsRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/settings", component: () => <AdminGuard><SettingsPage /></AdminGuard> });
const profileRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/profile", component: ProfilePage });
const usersRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/users", component: () => <AdminGuard><UserSearchProvider><Outlet /></UserSearchProvider></AdminGuard> });

const userSearchRoute = createRoute({ getParentRoute: () => usersRoute, path: "/", component: UsersPage });
const userCreateRoute = createRoute({ getParentRoute: () => usersRoute, path: "new", component: UserCreatePage });
const userDetailRoute = createRoute({ getParentRoute: () => usersRoute, path: "$userId", component: UserDetailPage });

const clientsRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/clients", component: () => <AdminGuard><ClientSearchProvider><Outlet /></ClientSearchProvider></AdminGuard> });
const clientSearchRoute = createRoute({ getParentRoute: () => clientsRoute, path: "/", component: ClientsPage });
const clientCreateRoute = createRoute({ getParentRoute: () => clientsRoute, path: "new", component: ClientCreatePage });
const clientRegistrationRoute = createRoute({ getParentRoute: () => clientsRoute, path: "registration", beforeLoad: () => { throw redirect({ to: "/activity/initial-access-tokens", replace: true }); } });
const clientDetailRoute = createRoute({ getParentRoute: () => clientsRoute, path: "$clientId", validateSearch: (search: Record<string, unknown>): { tab?: ClientTab } => ({ tab: clientTabs.find((tab) => tab === search.tab) }), component: ClientDetailPage });

const sessionRoute = createRoute({getParentRoute: () => protectedRoute, path: "/sessions", component: SessionsPage});

// Every activity page is for administrators: the guard is here, once, so a new page cannot miss it.
// A number is a search such as ?q=42, which the router has already parsed.
const text = (value: unknown) => typeof value === "string" || typeof value === "number" ? String(value) : undefined;
const activityRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/activity", component: () => <AdminGuard><Outlet /></AdminGuard> });
const activityIndexRoute = createRoute({ getParentRoute: () => activityRoute, path: "/", beforeLoad: () => { throw redirect({ to: "/activity/access", replace: true }); } });
const accessRoute = createRoute({ getParentRoute: () => activityRoute, path: "access", validateSearch: (search: Record<string, unknown>): { id?: string } => ({ id: text(search.id) }), component: AccessPage });
const sessionActivityRoutes = sessionKinds.map((kind) => createRoute({
  getParentRoute: () => activityRoute,
  path: kind,
  validateSearch: (search: Record<string, unknown>): { q?: string; status?: string } => ({ q: text(search.q), status: text(search.status) }),
  component: function SessionActivity() {
    const { q, status } = useSearch({ strict: false });
    return <SessionsPage key={`${kind} ${q} ${status}`} kind={kind} q={q} status={status} admin />;
  },
}));
const activityRoutes = activityKinds.map((kind) => createRoute({ getParentRoute: () => activityRoute, path: kind, component: () => <ActivityPage key={kind} kind={kind} /> }));
const initialTokensRoute = createRoute({ getParentRoute: () => activityRoute, path: "initial-access-tokens", component: InitialAccessTokensPage });

export const router = createRouter({
  routeTree: rootRoute.addChildren([loginRoute, setupRoute, createAccountRoute, confirmAccountRoute, forgotPasswordRoute, resetPasswordRoute, oidcContinueRoute, protectedRoute.addChildren([sessionRoute, activityRoute.addChildren([activityIndexRoute, accessRoute, ...sessionActivityRoutes, ...activityRoutes, initialTokensRoute]), dashboardRoute, dashboardAlias, auditRoute, metadataRoute, settingsRoute, profileRoute, clientsRoute.addChildren([clientSearchRoute, clientCreateRoute, clientRegistrationRoute, clientDetailRoute]), usersRoute.addChildren([userSearchRoute, userCreateRoute, userDetailRoute])])]),
  defaultNotFoundComponent: NotFoundPage,
});
declare module "@tanstack/react-router" { interface Register { router: typeof router; } }
