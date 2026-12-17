import { Server, Database, Globe, Zap, Route, Cloud, Container, Monitor, Router, HardDrive } from "lucide-react";
import type { ComponentType } from "react";

export type HostIconKey = "server" | "database" | "web" | "cache" | "jump" | "cloud" | "container" | "desktop" | "network" | "storage";

export const HOST_ICONS: Record<HostIconKey, ComponentType<{ size?: number }>> = {
  server: Server, database: Database, web: Globe, cache: Zap, jump: Route,
  cloud: Cloud, container: Container, desktop: Monitor, network: Router, storage: HardDrive,
};

export const HOST_ICON_LIST: { key: HostIconKey; label: string }[] = [
  { key: "server", label: "Server" }, { key: "database", label: "Database" }, { key: "web", label: "Web" },
  { key: "cache", label: "Cache" }, { key: "jump", label: "Jump host" }, { key: "cloud", label: "Cloud" },
  { key: "container", label: "Container" }, { key: "desktop", label: "Desktop" }, { key: "network", label: "Network" },
  { key: "storage", label: "Storage" },
];

export const hostIcon = (key: string): ComponentType<{ size?: number }> => HOST_ICONS[key as HostIconKey] ?? Server;
