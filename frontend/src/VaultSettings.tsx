import { useEffect, useState } from "react";
import { Lock, KeyRound, Download, Upload, FolderOpen, ShieldAlert } from "lucide-react";
import { api, errMsg, type VaultStatus, type TransferResult } from "./api";
import { Modal } from "./Modal";

const AUTOLOCK = [[0, "Never"], [1, "1 minute"], [5, "5 minutes"], [15, "15 minutes"], [30, "30 minutes"], [60, "1 hour"]] as const;
const summary = (r: TransferResult) => Object.entries(r.counts).map(([k, v]) => `${v} ${k.replace("_", " ")}`).join(" · ") + (r.skipped && Object.keys(r.skipped).length ? ` — skipped (already present): ${Object.entries(r.skipped).map(([k, v]) => `${v} ${k}`).join(", ")}` : "");

export function VaultSettings({ onLock, refresh }: { onLock: () => void; refresh: () => void }) {
  const [st, setSt] = useState<VaultStatus | null>(null); const [dlg, setDlg] = useState<null | "pw" | "export" | "import" | "sshcfg">(null);
  const load = () => api.vaultStatus().then(setSt); useEffect(() => { load(); }, []);
  return (<><h3 className="sec" style={{ marginTop: 10 }}>Vault &amp; security</h3>
    <div className="cc" style={{ width: "auto", maxWidth: 640 }}>
      <div style={{ display: "flex", alignItems: "center", gap: 8, color: "var(--muted)", fontSize: 12.5, marginBottom: 12 }}><FolderOpen size={14} /><span style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }} title={st?.path}>{st?.path}</span></div>
      {st?.saveError && <div className="errbox" style={{ marginTop: 0, marginBottom: 12 }}>Could not save the vault: {st.saveError}</div>}
      <div className="field"><label>Lock automatically after inactivity</label>
        <select className="input" value={st?.autoLockMin ?? 15} onChange={(e) => { api.vaultSetAutoLock(parseInt(e.target.value)).then(() => { load(); refresh(); }); }}>{AUTOLOCK.map(([m, n]) => <option key={m} value={m}>{n}</option>)}</select></div>
      <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
        <button className="btn" onClick={onLock}><Lock size={14} /> Lock now</button>
        <button className="btn" onClick={() => setDlg("pw")}><KeyRound size={14} /> Change password</button>
        <button className="btn" onClick={() => setDlg("export")}><Download size={14} /> Export…</button>
        <button className="btn" onClick={() => setDlg("import")}><Upload size={14} /> Import…</button>
        <button className="btn" onClick={() => setDlg("sshcfg")}><Upload size={14} /> Import SSH config…</button></div>
      <div style={{ color: "var(--muted)", fontSize: 12, marginTop: 12, lineHeight: 1.5 }}>The vault file is encrypted with your password. To use it on another computer, copy the file and open it from the lock screen. To share hosts with someone else, use Export (optionally without saved passwords).</div>
    </div>
    {dlg === "pw" && <ChangePw close={() => setDlg(null)} />}
    {dlg === "export" && <ExportDlg close={() => setDlg(null)} />}
    {dlg === "import" && <ImportDlg close={() => setDlg(null)} />}
    {dlg === "sshcfg" && <SshConfigDlg close={() => { setDlg(null); refresh(); }} />}
  </>);
}

function ChangePw({ close }: { close: () => void }) {
  const [o, setO] = useState(""); const [n, setN] = useState(""); const [n2, setN2] = useState(""); const [err, setErr] = useState(""); const [ok, setOk] = useState(false);
  const go = async () => { setErr(""); if (n !== n2) return setErr("New passwords do not match."); try { await api.vaultChangePassword(o, n); setOk(true); } catch (e) { setErr(errMsg(e)); } };
  return (<Modal title="Change vault password" ok={ok ? close : go} okLabel={ok ? "Done" : "Change password"} cancel={close}>
    {ok ? <div style={{ color: "var(--ok)" }}>Password changed. Older copies of the vault file still open with the old password.</div> : <>
      <div className="field"><label>Current password</label><input className="input" type="password" autoFocus value={o} onChange={(e) => setO(e.target.value)} /></div>
      <div className="field"><label>New password (min 8 characters)</label><input className="input" type="password" value={n} onChange={(e) => setN(e.target.value)} /></div>
      <div className="field"><label>Confirm new password</label><input className="input" type="password" value={n2} onChange={(e) => setN2(e.target.value)} onKeyDown={(e) => e.key === "Enter" && go()} /></div>
      {err && <div className="errbox">{err}</div>}</>}
  </Modal>);
}

function ExportDlg({ close }: { close: () => void }) {
  const [path, setPath] = useState(""); const [pw, setPw] = useState(""); const [pw2, setPw2] = useState(""); const [creds, setCreds] = useState(false); const [known, setKnown] = useState(true);
  const [err, setErr] = useState(""); const [res, setRes] = useState<TransferResult | null>(null); const [busy, setBusy] = useState(false);
  const pick = async () => { try { const p = await api.pickSave("Save export as", await api.exportName()); if (p) setPath(p); } catch (e) { setErr(errMsg(e)); } };
  const go = async () => {
    setErr(""); if (!path) return setErr("Choose where to save the file."); if (pw !== pw2) return setErr("Passwords do not match."); setBusy(true);
    try { setRes(await api.exportVault({ path, password: pw, includeCredentials: creds, includeKnownHosts: known })); } catch (e) { setErr(errMsg(e)); } finally { setBusy(false); }
  };
  return (<Modal wide title="Export hosts" ok={res ? close : go} okLabel={res ? "Done" : busy ? "Exporting…" : "Export"} cancel={close}>
    {res ? <><div style={{ color: "var(--ok)", marginBottom: 8 }}>Exported: {summary(res)}</div><div className="fp">{path}</div>
      <div style={{ color: "var(--muted)", marginTop: 10, fontSize: 12.5 }}>{creds ? "This file contains saved passwords. Share the file password through a different channel than the file itself." : "No saved passwords or key passphrases are in this file; the recipient will be asked for them on first connect."}</div></> : <>
      <div className="field"><label>Save to</label><div style={{ display: "flex", gap: 8 }}><input className="input" readOnly value={path} placeholder="Choose a file…" /><button className="btn" onClick={pick}>Choose…</button></div></div>
      <div className="field"><label>File password (protects the export)</label><input className="input" type="password" value={pw} onChange={(e) => setPw(e.target.value)} /></div>
      <div className="field"><label>Confirm file password</label><input className="input" type="password" value={pw2} onChange={(e) => setPw2(e.target.value)} /></div>
      <label className="switch" style={{ display: "flex", margin: "4px 0 8px" }}><input type="checkbox" checked={creds} onChange={(e) => setCreds(e.target.checked)} /> Include saved credentials (host passwords, key passphrases)</label>
      {creds && <div className="errbox" style={{ marginTop: 0, display: "flex", gap: 8 }}><ShieldAlert size={16} style={{ flex: "none" }} /> Anyone with the file and its password can use these credentials. Private key FILES are never included — only their paths.</div>}
      <label className="switch" style={{ display: "flex", margin: "8px 0" }}><input type="checkbox" checked={known} onChange={(e) => setKnown(e.target.checked)} /> Include trusted host keys (so the recipient is not asked to verify fingerprints again)</label>
      <div style={{ color: "var(--muted)", fontSize: 12 }}>Includes hosts, groups, jump chains, snippets and port forwards. Command history is never exported.</div>
      {err && <div className="errbox">{err}</div>}</>}
  </Modal>);
}

function ImportDlg({ close }: { close: () => void }) {
  const [path, setPath] = useState(""); const [pw, setPw] = useState(""); const [over, setOver] = useState(false);
  const [err, setErr] = useState(""); const [res, setRes] = useState<TransferResult | null>(null); const [busy, setBusy] = useState(false);
  const pick = async () => { try { const p = await api.pickOpen("Choose an export or vault file"); if (p) setPath(p); } catch (e) { setErr(errMsg(e)); } };
  const go = async () => { setErr(""); if (!path) return setErr("Choose a file first."); setBusy(true); try { setRes(await api.importVault(path, pw, over)); } catch (e) { setErr(errMsg(e)); } finally { setBusy(false); } };
  return (<Modal wide title="Import hosts" ok={res ? close : go} okLabel={res ? "Done" : busy ? "Importing…" : "Import"} cancel={close}>
    {res ? <><div style={{ color: "var(--ok)" }}>Imported: {summary(res)}</div><div style={{ color: "var(--muted)", marginTop: 8, fontSize: 12.5 }}>Reload the Hosts page to see the new entries.</div></> : <>
      <div className="field"><label>File</label><div style={{ display: "flex", gap: 8 }}><input className="input" readOnly value={path} placeholder="Choose an export (.shellkeep-export) or vault file…" /><button className="btn" onClick={pick}>Choose…</button></div></div>
      <div className="field"><label>File password</label><input className="input" type="password" value={pw} onChange={(e) => setPw(e.target.value)} onKeyDown={(e) => e.key === "Enter" && go()} /></div>
      <label className="switch" style={{ display: "flex", margin: "4px 0" }}><input type="checkbox" checked={over} onChange={(e) => setOver(e.target.checked)} /> Overwrite items that already exist here (otherwise they are kept)</label>
      <div style={{ color: "var(--muted)", fontSize: 12, marginTop: 6 }}>Items are matched by their unique id, so importing the same file twice is safe.</div>
      {err && <div className="errbox">{err}</div>}</>}
  </Modal>);
}

function SshConfigDlg({ close }: { close: () => void }) {
  const [path, setPath] = useState(""); const [err, setErr] = useState(""); const [busy, setBusy] = useState(false);
  const [res, setRes] = useState<{ imported: number; skipped: string[]; notes: string[] } | null>(null);
  const pick = async () => { try { const p = await api.pickOpen("Choose an SSH config file (e.g. ~/.ssh/config)"); if (p) setPath(p); } catch (e) { setErr(errMsg(e)); } };
  const go = async () => { setErr(""); if (!path) return setErr("Choose a file first."); setBusy(true); try { setRes(await api.importSSHConfig(path)); } catch (e) { setErr(errMsg(e)); } finally { setBusy(false); } };
  return (<Modal wide title="Import from SSH config" ok={res ? close : go} okLabel={res ? "Done" : busy ? "Importing…" : "Import"} cancel={close}>
    {res ? <><div style={{ color: "var(--ok)" }}>Imported {res.imported} host{res.imported === 1 ? "" : "s"}{res.skipped.length ? ` — ${res.skipped.length} already existed and were kept` : ""}.</div>
      {res.notes.length > 0 && <div className="errbox" style={{ marginTop: 10 }}><b>Not converted:</b><ul style={{ margin: "6px 0 0 18px", padding: 0 }}>{res.notes.map((n, i) => <li key={i}>{n}</li>)}</ul></div>}
      <div style={{ color: "var(--muted)", marginTop: 8, fontSize: 12.5 }}>Hosts that use a key file keep only its path; passwords are asked on first connect.</div></> : <>
      <div className="field"><label>File</label><div style={{ display: "flex", gap: 8 }}><input className="input" readOnly value={path} placeholder="Choose ~/.ssh/config (or output of `termius export-ssh-config`)…" /><button className="btn" onClick={pick}>Choose…</button></div></div>
      <div style={{ color: "var(--muted)", fontSize: 12, marginTop: 6 }}>Reads Host, HostName, User, Port, IdentityFile, ProxyJump and ProxyCommand wrappers (<code>ssh -W %h:%p jump</code>). Wildcard entries only provide defaults. Existing hosts with the same name are kept.</div>
      {err && <div className="errbox">{err}</div>}</>}
  </Modal>);
}
