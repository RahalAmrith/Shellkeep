import { useState } from "react";
import { Modal } from "./Modal";
import { X, Trash2, AlertTriangle, FolderOpen } from "lucide-react";
import { api, errMsg, type Host, type AzStatus, type Group } from "./api";
import { JumpEditor } from "./JumpEditor";
import { pathName, effectiveGroupJump } from "./groupUtil";
import { COLORS } from "./consts";
import { HOST_ICON_LIST, HOST_ICONS } from "./hostIcons";

const AUTHS: [Host["auth"], string][] = [["password", "Password"], ["key", "Key file"], ["agent", "SSH agent"], ["entra", "Azure CLI"]];

export function Editor({ host, hosts, groups, defaultGroup, az, done, close }: { host: Host | null; hosts: Host[]; groups: Group[]; defaultGroup?: string; az: AzStatus | null; done: () => void; close: () => void }) {
  const [f, setF] = useState<Host & { secret: string; keyData: string }>({ id: host?.id ?? "", label: host?.label ?? "", addr: host?.addr ?? "", port: host?.port ?? 22, user: host?.user ?? "", auth: host?.auth ?? "password", keyPath: host?.keyPath ?? "~/.ssh/id_ed25519", keyMode: host?.keyMode ?? "path", color: host?.color ?? COLORS[0], os: host?.os ?? "linux", icon: host?.icon ?? "server", tags: host?.tags ?? [], jump: host?.jump ?? [], groupId: host?.groupId ?? defaultGroup ?? "", jumpMode: host?.jumpMode ?? (defaultGroup ? "inherit" : "custom"), hasSecret: host?.hasSecret ?? false, hasKeyData: host?.hasKeyData ?? false, lastUsed: 0, secret: "", keyData: "" });
  const [tags, setTags] = useState((host?.tags ?? []).join(", "));
  const [err, setErr] = useState(""); const [busy, setBusy] = useState(false);
  const up = <K extends keyof typeof f>(k: K, v: (typeof f)[K]) => setF((p) => ({ ...p, [k]: v }));
  const byId = (id: string) => hosts.find((h) => h.id === id);
  const save = async () => {
    setBusy(true); setErr("");
    try { await api.save({ ...f, tags: tags.split(",").map((t) => t.trim()).filter(Boolean) }); done(); } catch (e) { setErr(errMsg(e)); } finally { setBusy(false); }
  };
  const [askDel, setAskDel] = useState(false);
  const del = async () => {
    setAskDel(false);
    try { await api.remove(host!.id); done(); } catch (e) { setErr("Cannot delete: " + errMsg(e)); }
  };
  return (<>
    <div className="scrim" onClick={close} />
    <aside className="panel">
      <header>{host ? "Edit host" : "New host"}<button className="iconbtn" onClick={close}><X size={16} /></button></header>
      <div className="body">
        <h3 className="sec">General</h3>
        <div className="field"><label>Label</label><input className="input" value={f.label} onChange={(e) => up("label", e.target.value)} placeholder="e.g. app-vm-07" autoFocus /></div>
        <div style={{ display: "grid", gridTemplateColumns: "1fr 90px", gap: 10 }}>
          <div className="field"><label>Address</label><input className="input" value={f.addr} onChange={(e) => up("addr", e.target.value)} placeholder="10.0.0.4 or host.example.com" /></div>
          <div className="field"><label>Port</label><input className="input" value={f.port || ""} onFocus={(e) => e.target.select()} onChange={(e) => up("port", parseInt(e.target.value) || 0)} /></div>
        </div>
        <div className="field"><label>Username {f.auth === "entra" && <span style={{ color: "var(--muted)" }}>(optional — taken from the Azure certificate)</span>}</label><input className="input" value={f.user} onChange={(e) => up("user", e.target.value)} /></div>
        <div className="field"><label>Tags (comma separated)</label><input className="input" value={tags} onChange={(e) => setTags(e.target.value)} placeholder="prod, db" /></div>
        <div className="field"><label>Colour</label><div className="swatches">{COLORS.map((c) => <i key={c} className={c === f.color ? "on" : ""} style={{ background: c }} onClick={() => up("color", c)} />)}</div></div>
        <div className="field"><label>Icon</label><div className="iconpick">{HOST_ICON_LIST.map(({ key, label }) => { const I = HOST_ICONS[key]; return <button type="button" key={key} className={"iconopt" + (f.icon === key ? " on" : "")} title={label} style={{ ["--c" as string]: f.color }} onClick={() => up("icon", key)}><I size={18} /></button>; })}</div></div>

        <h3 className="sec" style={{ marginTop: 22 }}>Authentication</h3>
        <div className="field"><div className="seg">{AUTHS.map(([k, n]) => <button key={k} className={f.auth === k ? "on" : ""} onClick={() => up("auth", k)}>{n}</button>)}</div></div>
        {f.auth === "password" && <div className="field"><label>Password {f.hasSecret && <span style={{ color: "var(--ok)" }}>· saved (leave blank to keep)</span>}</label><input className="input" type="password" value={f.secret} onChange={(e) => up("secret", e.target.value)} placeholder="Leave empty to be asked on connect" autoComplete="off" /></div>}
        {f.auth === "key" && <>
          <div className="field"><label>Key source</label><div className="seg">{([["path", "File path"], ["paste", "Paste key"]] as const).map(([m, n]) => <button key={m} className={f.keyMode === m ? "on" : ""} onClick={() => up("keyMode", m)}>{n}</button>)}</div></div>
          {f.keyMode === "path"
            ? <div className="field"><label>Private key file</label>
                <div style={{ display: "flex", gap: 8 }}>
                  <input className="input" value={f.keyPath} onChange={(e) => up("keyPath", e.target.value)} placeholder="~/.ssh/id_ed25519" />
                  <button className="btn" title="Browse…" onClick={async () => { try { const p = await api.pickOpen("Choose a private key file"); if (p) up("keyPath", p); } catch { /* cancelled */ } }}><FolderOpen size={15} /></button>
                </div>
                <div className="note" style={{ marginTop: 6 }}>The key's contents are saved in the vault too (encrypted), so a copy of the vault file still works on another machine even without this path.</div>
              </div>
            : <div className="field"><label>Private key contents {f.hasKeyData && <span style={{ color: "var(--ok)" }}>· saved (leave blank to keep)</span>}</label>
                <textarea className="input code" rows={7} value={f.keyData} onChange={(e) => up("keyData", e.target.value)} placeholder={f.hasKeyData ? "Leave blank to keep the saved key" : "-----BEGIN OPENSSH PRIVATE KEY-----\n…\n-----END OPENSSH PRIVATE KEY-----"} autoComplete="off" spellCheck={false} />
              </div>}
          <div className="field"><label>Key passphrase {f.hasSecret && <span style={{ color: "var(--ok)" }}>· saved</span>} <span style={{ color: "var(--muted)" }}>(optional)</span></label><input className="input" type="password" value={f.secret} onChange={(e) => up("secret", e.target.value)} autoComplete="off" /></div></>}
        {f.auth === "agent" && <div className="note">Uses the running ssh-agent (SSH_AUTH_SOCK).</div>}
        {f.auth === "entra" && <div className="note">{az === null ? "Checking Azure CLI…" : az.code ? <><AlertTriangle size={14} color="var(--warn)" /> Azure CLI: {az.code}. {az.detail}</> : <>Azure CLI {az.version} · signed in ({az.cloud}). A short-lived SSH certificate is requested on connect.</>}</div>}

        <h3 className="sec" style={{ marginTop: 22 }}>Group</h3>
        <div className="field"><select className="input" value={f.groupId} onChange={(e) => { const g = e.target.value; setF((p) => ({ ...p, groupId: g, jumpMode: g ? (p.jumpMode === "custom" && !p.jump.length ? "inherit" : p.jumpMode) : p.jumpMode === "inherit" ? "direct" : p.jumpMode })); }}><option value="">No group</option>{[...groups].sort((a, b) => pathName(groups, a.id).localeCompare(pathName(groups, b.id))).map((g) => <option key={g.id} value={g.id}>{pathName(groups, g.id)}</option>)}</select></div>

        <h3 className="sec" style={{ marginTop: 22 }}>Jump chain</h3>
        <div className="field"><div className="seg">{(f.groupId ? ["inherit", "direct", "custom"] : ["direct", "custom"]).map((m) => <button key={m} className={f.jumpMode === m || (m === "direct" && !f.groupId && f.jumpMode === "inherit") ? "on" : ""} onClick={() => up("jumpMode", m as Host["jumpMode"])}>{m === "inherit" ? "Inherit from group" : m === "direct" ? "Direct" : "Custom"}</button>)}</div></div>
        {f.jumpMode === "inherit" && f.groupId && <div className="note">{(() => { const e = effectiveGroupJump(groups, f.groupId); return e.length ? "Via " + e.map((id) => byId(id)?.label ?? "?").join(" → ") + " (from group “" + pathName(groups, f.groupId) + "”)" : "The group has no jump hosts — direct connection."; })()}</div>}
        {f.jumpMode === "direct" && <div className="note">Direct connection.</div>}
        {f.jumpMode === "custom" && <JumpEditor value={f.jump} onChange={(v) => up("jump", v)} hosts={hosts} excludeId={f.id} />}
        {err && <div className="errbox">{err}</div>}
      </div>
      <footer>{host && <button className="btn" onClick={() => setAskDel(true)} title="Delete host"><Trash2 size={15} /></button>}<span className="spacer" /><button className="btn" onClick={close}>Cancel</button><button className="btn primary" onClick={save} disabled={busy}>Save</button></footer>
    </aside>
    {askDel && <Modal title={`Delete “${host?.label}”?`} ok={del} okLabel="Delete" danger cancel={() => setAskDel(false)}><div style={{ color: "var(--muted)" }}>Saved password and settings for this host will be removed.</div></Modal>}
  </>);
}
