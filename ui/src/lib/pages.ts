import type { ReactElement } from "react";
import { IconActivity, IconBolt, IconClock, IconDashboard, IconExternal, IconFileText, IconKey, IconLayers, IconMonitor, IconServer, IconShield, IconSliders, IconUser, IconUsers, type IconProps } from "../icons";
import { activityKinds, activityLabels, type ActivityKind } from "./activity";
import { sessionKinds, sessionLabels, type SessionKind } from "./sessions";

type ActivityPath = `/activity/${"access" | SessionKind | ActivityKind | "initial-access-tokens"}`;

export interface NavPage {
  to: "/" | "/clients" | "/users" | "/audit" | "/metadata" | "/settings" | "/sessions" | "/profile" | ActivityPath;
  label: string;
  icon: (props: IconProps) => ReactElement;
  /** Other addresses that belong to this page. */
  under?: string;
}

/** A menu of pages, which has no page of its own. */
export interface NavGroup {
  id: string;
  label: string;
  icon: NavPage["icon"];
  /** Where all its pages are. */
  under: string;
  pages: NavPage[];
}

const activityIcons: Record<SessionKind | ActivityKind, NavPage["icon"]> = {
  "op-sessions": IconServer,
  "app-sessions": IconMonitor,
  "logout-events": IconExternal,
  transactions: IconActivity,
  codes: IconFileText,
  tokens: IconKey,
  consents: IconShield,
  refresh: IconClock,
};

export const activityPages: NavPage[] = [
  { to: "/activity/access", label: "Sign-ins", icon: IconUser },
  ...sessionKinds.map((kind): NavPage => ({ to: `/activity/${kind}`, label: sessionLabels[kind], icon: activityIcons[kind] })),
  ...activityKinds.map((kind): NavPage => ({ to: `/activity/${kind}`, label: activityLabels[kind], icon: activityIcons[kind] })),
  { to: "/activity/initial-access-tokens", label: "Initial access tokens", icon: IconLayers },
];

/** The pages in the sidebar and in search. */
export const adminPages: (NavPage | NavGroup)[] = [
  { to: "/", label: "Overview", icon: IconDashboard },
  { to: "/clients", label: "Clients", icon: IconBolt, under: "/clients/" },
  { to: "/users", label: "Users", icon: IconUsers, under: "/users/" },
  { id: "activity", label: "Activity", icon: IconActivity, under: "/activity/", pages: activityPages },
  { to: "/audit", label: "Audit log", icon: IconFileText },
  { to: "/metadata", label: "Server metadata", icon: IconServer },
  { to: "/settings", label: "Settings", icon: IconSliders },
];
export const ownPages: NavPage[] = [
  { to: "/sessions", label: "Your sessions", icon: IconClock },
  { to: "/profile", label: "My profile", icon: IconUser },
];
