import { useSettings, setSettings, isMac } from "./prefs";
import { SCHEMES, SCHEME_IDS } from "./themes";
import { schemeFor } from "./Terminal";
import { VaultSettings } from "./VaultSettings";
import { useUpdate, checkForUpdate } from "./update";
import { api } from "./api";

function Preview({ id, theme }: { id: string; theme: string }) {
  const t = schemeFor(id, theme);
  return (<div className="prev" style={{ background: t.background, color: t.foreground }}>
    <div><span style={{ color: t.green }}>user@host</span>:<span style={{ color: t.blue }}>~/app</span>$ ls --color</div>
    <div><span style={{ color: t.blue }}>src</span>  <span style={{ color: t.cyan }}>link</span>  <span style={{ color: t.yellow }}>notes.md</span>  <span style={{ color: t.red }}>error.log</span></div>
    <div style={{ display: "flex", gap: 3, marginTop: 4 }}>{[t.black, t.red, t.green, t.yellow, t.blue, t.magenta, t.cyan, t.white].map((c, i) => <i key={i} style={{ background: c, width: 14, height: 8, borderRadius: 2, display: "block", border: "1px solid rgba(128,128,128,.3)" }} />)}</div>
  </div>);
}

function UpdatesCard() {
  const s = useSettings(); const u = useUpdate(); const i = u.info;
  return (<div className="cc" style={{ width: "auto", maxWidth: 560 }}>
    <div style={{ marginBottom: 10 }}>Shellkeep <b>{u.version || "…"}</b>{u.checked && i && (i.available ? <span style={{ color: "var(--accent)" }}> · {i.latest} is available</span> : <span style={{ color: "var(--muted)" }}> · you are up to date</span>)}</div>
    {i?.available && <div className="field"><button className="btn primary" onClick={() => api.openRelease(i.url)}>View release {i.latest}</button>{s.skippedVersion === i.latest && <span style={{ color: "var(--muted)", marginLeft: 10 }}>(hidden from the banner)</span>}</div>}
    {u.error && <div className="errbox">{u.error}</div>}
    <div className="field"><button className="btn" disabled={u.checking} onClick={() => { setSettings({ skippedVersion: "" }); checkForUpdate(true); }}>{u.checking ? "Checking…" : "Check for updates"}</button></div>
    <label className="switch"><input type="checkbox" checked={s.checkUpdates} onChange={(e) => setSettings({ checkUpdates: e.target.checked })} /> Check for updates automatically (about once a day)</label>
    <div style={{ color: "var(--muted)", fontSize: 12, marginTop: 6 }}>Asks GitHub for the latest release. Nothing about your hosts or vault is sent. Updates are never installed automatically: you download them from the release page.</div>
  </div>);
}

export function SettingsPage({ theme, onLock, refreshVault, onImported }: { theme: string; onLock: () => void; refreshVault: () => void; onImported?: () => void }) {
  const s = useSettings();
  return (<div className="vault"><h3 className="sec">Terminal colour scheme</h3>
    <div className="grid" style={{ gridTemplateColumns: "repeat(auto-fill,minmax(250px,1fr))" }}>
      {["auto", ...SCHEME_IDS].map((id) => <button key={id} className={"schemecard" + (s.scheme === id ? " on" : "")} onClick={() => setSettings({ scheme: id })}>
        <Preview id={id} theme={theme} /><div style={{ marginTop: 8, fontWeight: 600 }}>{id === "auto" ? "Match app theme" : SCHEMES[id].name}</div></button>)}</div>
    <h3 className="sec" style={{ marginTop: 10 }}>Terminal</h3>
    <div className="cc" style={{ width: "auto", maxWidth: 560 }}>
      <div className="field"><label>Font size: {s.fontSize}px</label><input type="range" min={10} max={22} value={s.fontSize} onChange={(e) => setSettings({ fontSize: parseInt(e.target.value) })} style={{ width: "100%" }} /></div>
      <label className="switch"><input type="checkbox" checked={s.autocomplete} onChange={(e) => setSettings({ autocomplete: e.target.checked })} /> Suggest commands from history while typing (→ accepts)</label>
    </div>
    <h3 className="sec" style={{ marginTop: 10 }}>Copy &amp; paste</h3>
    <div className="cc" style={{ width: "auto", maxWidth: 560 }}>
      {isMac ? <div style={{ color: "var(--muted)" }}>On macOS, ⌘C copies and ⌘V pastes. Ctrl+C still interrupts the running process.</div> : <>
        <label className="switch" style={{ display: "flex", gap: 8, alignItems: "flex-start" }}><input type="radio" name="copyMode" checked={s.copyMode === "ctrlshift"} onChange={() => setSettings({ copyMode: "ctrlshift" })} />
          <span><b>Ctrl+Shift+C / Ctrl+Shift+V</b><br /><span style={{ color: "var(--muted)", fontSize: 12 }}>Copy the selection and paste with keyboard shortcuts.</span></span></label>
        <label className="switch" style={{ display: "flex", gap: 8, alignItems: "flex-start", marginTop: 10 }}><input type="radio" name="copyMode" checked={s.copyMode === "select"} onChange={() => setSettings({ copyMode: "select" })} />
          <span><b>Select to copy, right-click to paste</b><br /><span style={{ color: "var(--muted)", fontSize: 12 }}>Selecting text copies it automatically; right-click pastes the clipboard.</span></span></label>
        <div style={{ color: "var(--muted)", fontSize: 12, marginTop: 10 }}>Ctrl+C always sends an interrupt to the running process.</div></>}
    </div>
    <h3 className="sec" style={{ marginTop: 10 }}>Updates</h3>
    <UpdatesCard />
    <VaultSettings onLock={onLock} refresh={refreshVault} />
  </div>);
}
