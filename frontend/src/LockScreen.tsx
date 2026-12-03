import { useEffect, useState } from "react";
import { Lock, FolderOpen, Loader2 } from "lucide-react";
import { Logo } from "./Logo";
import { api, errMsg, type VaultStatus } from "./api";

export function LockScreen({ status, onUnlocked, relock }: { status: VaultStatus; onUnlocked: () => void; relock: boolean }) {
  const [mode, setMode] = useState<"open" | "create">(status.exists ? "open" : "create");
  const [path, setPath] = useState(status.exists ? status.path : "");
  const [savePath, setSavePath] = useState(status.defaultPath);
  const [pw, setPw] = useState(""); const [pw2, setPw2] = useState("");
  const [busy, setBusy] = useState(false); const [err, setErr] = useState("");
  useEffect(() => { if (status.exists && !path) setPath(status.path); }, [status.path, status.exists]);
  const short = (p: string) => (p.length > 56 ? "…" + p.slice(-55) : p);
  const switchTo = (m: "open" | "create") => { setMode(m); setErr(""); setPw(""); setPw2(""); };

  const choose = async () => { setErr(""); try { const p = await api.pickOpen("Open vault file"); if (p) setPath(p); } catch (e) { setErr(errMsg(e)); } };
  const chooseSave = async () => { setErr(""); try { const p = await api.pickSave("Where should the new vault be saved?", savePath.split("/").pop() || "vault.shellkeep"); if (p) setSavePath(p); } catch (e) { setErr(errMsg(e)); } };
  const submit = async () => {
    setErr("");
    if (mode === "create") { if (pw.length < 8) return setErr("Password must be at least 8 characters."); if (pw !== pw2) return setErr("Passwords do not match."); }
    else if (!path) return setErr("Choose a vault file first.");
    setBusy(true);
    try { if (mode === "create") await api.vaultCreate(savePath, pw); else await api.vaultUnlock(path, pw); setPw(""); setPw2(""); onUnlocked(); }
    catch (e) { setErr(errMsg(e)); } finally { setBusy(false); }
  };
  return (<div className="lockscreen"><div className="lockcard">
    <div className="lockicon"><Logo size={64} /></div>
    <h2 style={{ margin: "14px 0 4px" }}>{relock ? "Vault locked" : "Welcome to Shellkeep"}</h2>
    <div style={{ color: "var(--muted)", marginBottom: 16 }}>{relock ? "Locked after inactivity or by request. Running sessions stay connected." : "Your hosts and settings live in one encrypted vault file."}</div>
    <div className="seg" style={{ marginBottom: 16 }}>
      <button className={mode === "create" ? "on" : ""} onClick={() => switchTo("create")}>Create new vault</button>
      <button className={mode === "open" ? "on" : ""} onClick={() => switchTo("open")}>Open existing vault</button></div>

    {mode === "create" && <div className="vpath" title={savePath}><FolderOpen size={15} /><span>{short(savePath)}</span><button className="linkbtn" onClick={chooseSave}>Change location…</button></div>}
    {mode === "open" && <div className="vpath" title={path}><FolderOpen size={15} /><span>{path ? short(path) : "No file selected"}</span><button className="linkbtn" onClick={choose}>{path ? "Choose another…" : "Choose file…"}</button></div>}
    <div className="field" style={{ marginTop: 14 }}><label>{mode === "create" ? "New password" : "Password"}</label>
      <input className="input" type="password" autoFocus value={pw} onChange={(e) => setPw(e.target.value)} onKeyDown={(e) => e.key === "Enter" && submit()} autoComplete="off" /></div>
    {mode === "create" && <div className="field"><label>Confirm password</label><input className="input" type="password" value={pw2} onChange={(e) => setPw2(e.target.value)} onKeyDown={(e) => e.key === "Enter" && submit()} autoComplete="off" /></div>}
    {err && <div className="errbox" style={{ marginTop: 0, marginBottom: 12 }}>{err}</div>}
    <button className="btn primary" style={{ width: "100%", justifyContent: "center", height: 40 }} disabled={busy || !pw || (mode === "open" && !path)} onClick={submit}>{busy ? <Loader2 size={16} className="spin" /> : <Lock size={15} />}{mode === "create" ? "Create & unlock" : "Unlock"}</button>
    <div style={{ color: "var(--muted)", fontSize: 11.5, marginTop: 18, lineHeight: 1.5 }}>Encrypted with Argon2id + XChaCha20-Poly1305. There is no password recovery — remember the password{mode === "create" ? ". You can copy the vault file to another computer and open it there." : ", and keep a copy of the file."}</div>
  </div></div>);
}
