import type { ReactElement } from "react";
import { IconActivity, IconBolt, IconCheckCircle, IconClock, IconDashboard, IconFileText, IconKey, IconLayers, IconMonitor, IconServer, IconSliders, IconUser, IconUsers, type IconProps } from "../icons";

type ActivityPath = `/activity/${"access" | "sessions" | "sign-in-requests" | "records" | "initial-access-tokens"}`;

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

export const activityPages: NavPage[] = [
  { to: "/activity/access", label: "Access", icon: IconUser },
  { to: "/activity/sessions", label: "Sessions", icon: IconMonitor },
  { to: "/activity/sign-in-requests", label: "Sign-in requests", icon: IconCheckCircle },
  { to: "/activity/records", label: "All records", icon: IconLayers },
  { to: "/activity/initial-access-tokens", label: "Initial access tokens", icon: IconKey },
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
