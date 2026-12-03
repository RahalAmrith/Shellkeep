import { useCallback, useEffect, useRef, useState } from "react";
import { api, type VaultStatus } from "./api";
import { LockScreen } from "./LockScreen";
import App from "./App";

export default function Root() {
  const [status, setStatus] = useState<VaultStatus | null>(null);
  const [everUnlocked, setEver] = useState(false); const [tick, setTick] = useState(0);
  const refresh = useCallback(() => api.vaultStatus().then((s) => { setStatus(s); return s; }), []);
  useEffect(() => { refresh().then((s) => { if (s.unlocked) { setEver(true); setTick((t) => t + 1); } }); }, []);
  const unlocked = !!status?.unlocked;
  const lock = useCallback(async () => { try { await api.vaultLock(); } catch { /* already locked */ } refresh(); }, [refresh]);

  // auto-lock after inactivity (setting lives in the backend config)
  const timer = useRef<number | undefined>(undefined); const mins = status?.autoLockMin ?? 0;
  useEffect(() => {
    if (!unlocked || mins <= 0) return;
    const arm = () => { window.clearTimeout(timer.current); timer.current = window.setTimeout(lock, mins * 60_000); };
    const evs = ["mousemove", "mousedown", "keydown", "wheel", "touchstart"] as const;
    evs.forEach((e) => window.addEventListener(e, arm, { passive: true })); arm();
    return () => { evs.forEach((e) => window.removeEventListener(e, arm)); window.clearTimeout(timer.current); };
  }, [unlocked, mins, lock]);
  // ⌘L locks (macOS)
  useEffect(() => { const k = (e: KeyboardEvent) => { if (unlocked && e.metaKey && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "l") { e.preventDefault(); lock(); } }; window.addEventListener("keydown", k); return () => window.removeEventListener("keydown", k); }, [unlocked, lock]);

  const onUnlocked = async () => { const s = await refresh(); if (s.unlocked) { setEver(true); setTick((t) => t + 1); } };
  if (!status) return <div className="lockscreen" />;
  return (<>
    {everUnlocked && <div style={{ visibility: unlocked ? "visible" : "hidden", height: "100%" }} aria-hidden={!unlocked}><App unlockTick={tick} onLock={lock} refreshVault={refresh} /></div>}
    {!unlocked && <LockScreen status={status} onUnlocked={onUnlocked} relock={everUnlocked} />}
  </>);
}
