import { useSyncExternalStore } from "react";
export type Settings = { scheme: string; fontSize: number; autocomplete: boolean; checkUpdates: boolean; skippedVersion: string; lastUpdateCheck: number; copyMode: "ctrlshift" | "select" };
const KEY = "shellkeep.settings.v1";
const defaults: Settings = { scheme: "auto", fontSize: 13, autocomplete: true, checkUpdates: true, skippedVersion: "", lastUpdateCheck: 0, copyMode: "ctrlshift" };
let cur: Settings = (() => { try { return { ...defaults, ...JSON.parse(localStorage.getItem(KEY) || "{}") }; } catch { return defaults; } })();
const subs = new Set<() => void>();
export const getSettings = () => cur;
export function setSettings(p: Partial<Settings>) { cur = { ...cur, ...p }; try { localStorage.setItem(KEY, JSON.stringify(cur)); } catch { /* ignore */ } subs.forEach((f) => f()); }
export const useSettings = () => useSyncExternalStore((f) => { subs.add(f); return () => { subs.delete(f); }; }, () => cur);
export const isMac = /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);
