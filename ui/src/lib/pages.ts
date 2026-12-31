import type { ReactElement } from "react";
import { IconActivity, IconBolt, IconClock, IconDashboard, IconFileText, IconServer, IconSliders, IconUser, IconUsers, type IconProps } from "../icons";

export interface NavPage {
  to: "/" | "/clients" | "/users" | "/activity/transactions" | "/audit" | "/metadata" | "/settings" | "/sessions" | "/profile";
  label: string;
  icon: (props: IconProps) => ReactElement;
  /** Other addresses that belong to this page. */
  under?: string;
}

/** The pages in the sidebar and in search. */
export const adminPages: NavPage[] = [
  { to: "/", label: "Overview", icon: IconDashboard },
  { to: "/clients", label: "Clients", icon: IconBolt, under: "/clients/" },
  { to: "/users", label: "Users", icon: IconUsers, under: "/users/" },
  { to: "/activity/transactions", label: "Activity", icon: IconActivity, under: "/activity/" },
  { to: "/audit", label: "Audit log", icon: IconFileText },
  { to: "/metadata", label: "Server metadata", icon: IconServer },
  { to: "/settings", label: "Settings", icon: IconSliders },
];
export const ownPages: NavPage[] = [
  { to: "/sessions", label: "Your sessions", icon: IconClock },
  { to: "/profile", label: "My profile", icon: IconUser },
];
