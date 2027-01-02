import { type AsyncRouteComponent, createRootRoute, createRoute, createRouter, lazyRouteComponent, Outlet, redirect } from "@tanstack/react-router";
import { AdminGuard, AuthGuard } from "./components/AuthGuard";
import { ClientSearchProvider } from "./context/ClientSearchContext";
import { UserSearchProvider } from "./context/UserSearchContext";
import { activityKinds, type ActivityKind } from "./lib/activity";
import { clientTabs, type ClientTab } from "./lib/clients";
import { safeRedirect } from "./lib/navigation";
import LoginPage from "./pages/Login";
import NotFoundPage from "./pages/NotFound";

// Pages load when they are first opened, so signing in does not download the
// console. The sign-in page is in the main file, since most visits start there.
const AccessPage = lazyRouteComponent(() => import("./pages/Access"));
const AuditLogPage = lazyRouteComponent(() => import("./pages/AuditLog"));
const ApiResourcesPage = lazyRouteComponent(() => import("./pages/ApiResources"));
const ClientCreatePage = lazyRouteComponent(() => import("./pages/ClientCreate"));
const ClientDetailPage = lazyRouteComponent(() => import("./pages/ClientDetail"));
const ClientsPage = lazyRouteComponent(() => import("./pages/Clients"));
const ConfirmAccountPage = lazyRouteComponent(() => import("./pages/ConfirmAccount"));
const CreateAccountPage = lazyRouteComponent(() => import("./pages/CreateAccount"));
const DashboardPage = lazyRouteComponent(() => import("./pages/Dashboard"));
const ForgotPasswordPage = lazyRouteComponent(() => import("./pages/ForgotPassword"));
const InitialAccessTokensPage = lazyRouteComponent(() => import("./pages/InitialAccessTokens"));
const KeysPage = lazyRouteComponent(() => import("./pages/Keys"));
const OIDCContinuePage = lazyRouteComponent(() => import("./pages/OIDCContinue"));
const ProfilePage = lazyRouteComponent(() => import("./pages/Profile"));
const RecordsPage = lazyRouteComponent(() => import("./pages/Records"));
const ResetPasswordPage = lazyRouteComponent(() => import("./pages/ResetPassword"));
const ServerMetadataPage = lazyRouteComponent(() => import("./pages/ServerMetadata"));
const SessionsPage = lazyRouteComponent(() => import("./pages/Sessions"));
const SettingsPage = lazyRouteComponent(() => import("./pages/Settings"));
const SignInRequestsPage = lazyRouteComponent(() => import("./pages/SignInRequests"));
const UserCreatePage = lazyRouteComponent(() => import("./pages/UserCreate"));
const UserDetailPage = lazyRouteComponent(() => import("./pages/UserDetail"));
const VerifyEmailPage = lazyRouteComponent(() => import("./pages/VerifyEmail"));
const UsersPage = lazyRouteComponent(() => import("./pages/Users"));

/** A page for administrators only. With `preload`, the router fetches the page before it leaves the last one. */
const adminOnly = (Page: AsyncRouteComponent<unknown>) =>
  Object.assign(() => <AdminGuard><Page /></AdminGuard>, { preload: Page.preload });

// Lists keep their filters in the address. A number is a search such as ?q=42, which the router has already parsed.
const text = (value: unknown) => typeof value === "string" || typeof value === "number" ? String(value) : undefined;
/** A day, or an exact time such as the start of the last 24 hours. */
const time = (value: unknown) => typeof value === "string" && /^\d{4}-\d\d-\d\d(T.+)?$/.test(value) && !Number.isNaN(Date.parse(value)) ? value : undefined;
interface ListSearch { q?: string; status?: string; page?: number }
const listSearch = (search: Record<string, unknown>): ListSearch => ({ q: text(search.q), status: text(search.status), page: Number.isInteger(search.page) && Number(search.page) > 1 ? Number(search.page) : undefined });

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
// Not under protectedRoute: AuthGuard would put the whole address, with the link's token, in the query of the sign-in page.
const verifyEmailRoute = createRoute({ getParentRoute: () => rootRoute, path: "/verify-email", component: VerifyEmailPage });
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
const metadataRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/metadata", component: adminOnly(ServerMetadataPage) });
const auditRoute = createRoute({
  getParentRoute: () => protectedRoute,
  path: "/audit",
  validateSearch: (search: Record<string, unknown>): { q?: string; page?: number; action?: string; result?: string; from?: string; to?: string } => ({ q: text(search.q), page: listSearch(search).page, action: text(search.action), result: text(search.result), from: time(search.from), to: time(search.to) }),
  component: adminOnly(AuditLogPage),
});
const resourcesRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/resources", component: adminOnly(ApiResourcesPage) });
const keysRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/keys", component: adminOnly(KeysPage) });
const settingsRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/settings", component: adminOnly(SettingsPage) });
const profileRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/profile", component: ProfilePage });
const usersRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/users", component: () => <AdminGuard><UserSearchProvider><Outlet /></UserSearchProvider></AdminGuard> });

const userSearchRoute = createRoute({ getParentRoute: () => usersRoute, path: "/", component: UsersPage });
const userCreateRoute = createRoute({ getParentRoute: () => usersRoute, path: "new", component: UserCreatePage });
const userDetailRoute = createRoute({ getParentRoute: () => usersRoute, path: "$userId", component: UserDetailPage });

const clientsRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/clients", component: () => <AdminGuard><ClientSearchProvider><Outlet /></ClientSearchProvider></AdminGuard> });
const clientSearchRoute = createRoute({ getParentRoute: () => clientsRoute, path: "/", component: ClientsPage });
const clientCreateRoute = createRoute({ getParentRoute: () => clientsRoute, path: "new", component: ClientCreatePage });
const initialTokensRoute = createRoute({ getParentRoute: () => clientsRoute, path: "initial-access-tokens", validateSearch: listSearch, component: InitialAccessTokensPage });
const clientRegistrationRoute = createRoute({ getParentRoute: () => clientsRoute, path: "registration", beforeLoad: () => { throw redirect({ to: "/clients/initial-access-tokens", replace: true }); } });
const clientDetailRoute = createRoute({ getParentRoute: () => clientsRoute, path: "$clientId", validateSearch: (search: Record<string, unknown>): { tab?: ClientTab } => ({ tab: clientTabs.find((tab) => tab === search.tab) }), component: ClientDetailPage });

const sessionRoute = createRoute({
  getParentRoute: () => protectedRoute,
  path: "/sessions",
  validateSearch: listSearch,
  component: SessionsPage,
});

// Every activity page is for administrators: the guard is here, once, so a new page cannot miss it.
const activityRoute = createRoute({ getParentRoute: () => protectedRoute, path: "/activity", component: () => <AdminGuard><Outlet /></AdminGuard> });
const activityIndexRoute = createRoute({ getParentRoute: () => activityRoute, path: "/", beforeLoad: () => { throw redirect({ to: "/activity/access", replace: true }); } });
const accessRoute = createRoute({
  getParentRoute: () => activityRoute,
  path: "access",
  validateSearch: (search: Record<string, unknown>): { q?: string; page?: number; subject?: string; show?: string; id?: string } => ({ q: text(search.q), page: listSearch(search).page, subject: text(search.subject), show: text(search.show), id: text(search.id) }),
  component: AccessPage,
});
const allSessionsRoute = createRoute({ getParentRoute: () => activityRoute, path: "sessions", validateSearch: listSearch, component: Object.assign(() => <SessionsPage admin />, { preload: SessionsPage.preload }) });
const signInRequestsRoute = createRoute({ getParentRoute: () => activityRoute, path: "sign-in-requests", validateSearch: listSearch, component: SignInRequestsPage });
// These were three lists before they became one page.
const oldSessionRoutes = ["op-sessions", "app-sessions", "logout-events"].map((path) => createRoute({
  getParentRoute: () => activityRoute,
  path,
  validateSearch: listSearch,
  beforeLoad: ({ search: { q, status } }) => { throw redirect({ to: "/activity/sessions", search: { q, status }, replace: true }); },
}));
const tokenSearch = (search: Record<string, unknown>): ListSearch & { grantType?: string; audience?: string } => ({ ...listSearch(search), grantType: text(search.grantType), audience: text(search.audience) });
const recordsRoute = createRoute({
  getParentRoute: () => activityRoute,
  path: "records",
  validateSearch: (search: Record<string, unknown>): ReturnType<typeof tokenSearch> & { kind?: ActivityKind | "" } => ({ kind: activityKinds.find((kind) => kind === search.kind), ...tokenSearch(search) }),
  component: RecordsPage,
});
// Each kind of record had a page of its own.
const oldRecordRoutes = activityKinds.map((kind) => createRoute({
  getParentRoute: () => activityRoute,
  path: kind,
  validateSearch: tokenSearch,
  beforeLoad: ({ search: { q, status, grantType, audience } }) => { throw redirect({ to: "/activity/records", search: { kind, q, status, grantType, audience }, replace: true }); },
}));
const oldInitialTokensRoute = createRoute({ getParentRoute: () => activityRoute, path: "initial-access-tokens", validateSearch: listSearch, beforeLoad: ({ search: { q, page } }) => { throw redirect({ to: "/clients/initial-access-tokens", search: { q, page }, replace: true }); } });

export const router = createRouter({
  routeTree: rootRoute.addChildren([loginRoute, setupRoute, createAccountRoute, confirmAccountRoute, forgotPasswordRoute, resetPasswordRoute, verifyEmailRoute, oidcContinueRoute, protectedRoute.addChildren([sessionRoute, activityRoute.addChildren([activityIndexRoute, accessRoute, allSessionsRoute, signInRequestsRoute, recordsRoute, ...oldSessionRoutes, ...oldRecordRoutes, oldInitialTokensRoute]), dashboardRoute, dashboardAlias, auditRoute, metadataRoute, resourcesRoute, keysRoute, settingsRoute, profileRoute, clientsRoute.addChildren([clientSearchRoute, clientCreateRoute, initialTokensRoute, clientRegistrationRoute, clientDetailRoute]), usersRoute.addChildren([userSearchRoute, userCreateRoute, userDetailRoute])])]),
  defaultNotFoundComponent: NotFoundPage,
  // Pointing at a link fetches its page, so most are ready when clicked.
  defaultPreload: "intent",
});
declare module "@tanstack/react-router" { interface Register { router: typeof router; } }
