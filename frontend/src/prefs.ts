import { useSyncExternalStore } from "react";
export type Settings = { scheme: string; fontSize: number; autocomplete: boolean };
const KEY = "shellkeep.settings.v1";
const defaults: Settings = { scheme: "auto", fontSize: 13, autocomplete: true };
let cur: Settings = (() => { try { return { ...defaults, ...JSON.parse(localStorage.getItem(KEY) || "{}") }; } catch { return defaults; } })();
const subs = new Set<() => void>();
export const getSettings = () => cur;
export function setSettings(p: Partial<Settings>) { cur = { ...cur, ...p }; try { localStorage.setItem(KEY, JSON.stringify(cur)); } catch { /* ignore */ } subs.forEach((f) => f()); }
export const useSettings = () => useSyncExternalStore((f) => { subs.add(f); return () => { subs.delete(f); }; }, () => cur);
