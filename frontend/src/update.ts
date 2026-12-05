import { useSyncExternalStore } from "react";
import { api, errMsg, type UpdateInfo } from "./api";
import { getSettings, setSettings } from "./prefs";

type State = { info: UpdateInfo | null; checking: boolean; error: string; version: string; checked: boolean };
let st: State = { info: null, checking: false, error: "", version: "", checked: false };
const subs = new Set<() => void>();
const set = (p: Partial<State>) => { st = { ...st, ...p }; subs.forEach((f) => f()); };
export const useUpdate = () => useSyncExternalStore((f) => { subs.add(f); return () => { subs.delete(f); }; }, () => st);

const DAY = 24 * 3600 * 1000;
/** Ask GitHub for the newest release. `manual` ignores the opt-out and the once-a-day throttle. */
export async function checkForUpdate(manual = false) {
  if (st.checking) return;
  const s = getSettings();
  if (!manual && (!s.checkUpdates || Date.now() - s.lastUpdateCheck < DAY)) return;
  set({ checking: true, error: "" });
  try {
    const [info, version] = await Promise.all([api.checkUpdate(), st.version ? Promise.resolve(st.version) : api.appVersion()]);
    setSettings({ lastUpdateCheck: Date.now() });
    set({ info, version, checked: true });
  } catch (e) { if (manual) set({ error: errMsg(e) }); } finally { set({ checking: false }); }
}
export async function loadVersion() { try { set({ version: await api.appVersion() }); } catch { /* ignore */ } }

/** The update to announce, or null when none / skipped by the user. */
export const pendingUpdate = (s: State, skipped: string) => (s.info?.available && s.info.latest !== skipped ? s.info : null);
