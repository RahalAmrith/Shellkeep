import { useEffect, useState } from "react";
import { Terminal as TermIcon, FolderOpen, Boxes, Trash2, Copy, RotateCw, CheckCircle2, XCircle, Search } from "lucide-react";
import { api, type ConnRecord, type CmdRecord, type Host } from "./api";
import { Modal } from "./Modal";

const when = (ms: number) => new Date(ms).toLocaleString(undefined, { month: "short", day: "2-digit", hour: "2-digit", minute: "2-digit" });
const dur = (a: number, b: number) => { if (!b) return "active/unknown"; const s = Math.round((b - a) / 1000); return s < 60 ? s + " s" : s < 3600 ? Math.floor(s / 60) + " min " + (s % 60) + " s" : Math.floor(s / 3600) + " h " + Math.floor((s % 3600) / 60) + " min"; };

const reconnectKind = (k: ConnRecord["kind"]): "terminal" | "sftp" | "kube" | null => (k === "terminal" ? "terminal" : k === "sftp" ? "sftp" : k === "kubernetes" ? "kube" : null);

export function HistoryPage({ hosts, open }: { hosts: Host[]; open: (h: Host, k: "terminal" | "sftp" | "kube") => void }) {
  const [tab, setTab] = useState<"conn" | "cmd">("conn");
  const [conns, setConns] = useState<ConnRecord[]>([]); const [cmds, setCmds] = useState<CmdRecord[]>([]); const [q, setQ] = useState("");
  const [on, setOn] = useState(true); const [confirm, setConfirm] = useState(false); const [copied, setCopied] = useState(0);
  const load = () => { api.connections().then(setConns); api.commands(q).then(setCmds); };
  useEffect(() => { load(); api.historyEnabled().then(setOn); }, []);
  useEffect(() => { const t = setTimeout(() => api.commands(q).then(setCmds), 150); return () => clearTimeout(t); }, [q]);
  const hostOf = (id: string) => hosts.find((h) => h.id === id);
  const label = (id: string) => hostOf(id)?.label ?? "(deleted host)";
  return (<div className="vault">
    <div className="toolbar"><div className="seg" style={{ width: 280 }}><button className={tab === "conn" ? "on" : ""} onClick={() => setTab("conn")}>Connections</button><button className={tab === "cmd" ? "on" : ""} onClick={() => setTab("cmd")}>Commands</button></div><span className="spacer" />
      <label className="switch"><input type="checkbox" checked={on} onChange={(e) => { setOn(e.target.checked); api.setHistoryEnabled(e.target.checked); }} /> Record typed commands</label>
      <button className="btn" onClick={() => setConfirm(true)}><Trash2 size={14} /> Clear {tab === "conn" ? "connections" : "commands"}</button></div>
    {tab === "conn" ? (conns.length === 0 ? <div className="empty">No connections yet. They appear here after you open a terminal or SFTP session.</div> :
      <div className="card" style={{ display: "block", padding: 0 }}>{conns.map((c) => { const h = hostOf(c.hostId); return <div className="row hrow" key={c.id}>
        <span className="n">{c.status === "ok" ? <CheckCircle2 size={15} color="var(--ok)" /> : <XCircle size={15} color="var(--err)" />}{c.kind === "terminal" ? <TermIcon size={14} color="var(--muted)" /> : c.kind === "sftp" ? <FolderOpen size={14} color="var(--muted)" /> : <Boxes size={14} color="var(--muted)" />}<b style={{ fontWeight: 600 }}>{c.hostLabel}</b></span>
        <span className="m">{when(c.started)}</span><span className="m">{dur(c.started, c.ended)}</span>
        <span className="m" title={c.detail} style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap", color: c.status === "failed" ? "var(--err)" : undefined }}>{c.status === "failed" ? c.detail : ""}</span>
        <button className="btn sm" disabled={!h || !reconnectKind(c.kind)} onClick={() => { const k = reconnectKind(c.kind); if (h && k) open(h, k); }}><RotateCw size={12} /> Reconnect</button></div>; })}</div>)
    : <>
      <div className="search" style={{ marginBottom: 14, maxWidth: 520 }}><Search size={15} /><input placeholder="Search commands…" value={q} onChange={(e) => setQ(e.target.value)} /></div>
      {!on && <div className="note">Command recording is off. Existing entries are kept until you clear them.</div>}
      {cmds.length === 0 ? <div className="empty">No commands recorded yet.<br />Typed commands are stored encrypted on this computer and power the suggestions you see while typing in a terminal.</div> :
        <div className="card" style={{ display: "block", padding: 0 }}>{cmds.map((c) => <div className="row hrow" style={{ gridTemplateColumns: "1fr 130px 70px 160px 70px" }} key={c.id}>
          <code className="cmdtxt">{c.cmd}</code><span className="m">{label(c.hostId)}</span><span className="m">× {c.count}</span><span className="m">{when(c.lastUsed)}</span>
          <span style={{ display: "flex" }}><button className="iconbtn" title="Copy" onClick={() => { navigator.clipboard?.writeText(c.cmd); setCopied(c.id); setTimeout(() => setCopied(0), 1200); }}>{copied === c.id ? <CheckCircle2 size={14} color="var(--ok)" /> : <Copy size={14} />}</button>
            <button className="iconbtn" title="Delete" onClick={() => api.deleteCommand(c.id).then(load)}><Trash2 size={14} /></button></span></div>)}</div>}</>}
    {confirm && <Modal title={`Clear ${tab === "conn" ? "connection" : "command"} history?`} danger okLabel="Clear" cancel={() => setConfirm(false)} ok={() => { (tab === "conn" ? api.clearConnections() : api.clearCommands()).then(() => { setConfirm(false); load(); }); }}><div style={{ color: "var(--muted)" }}>This cannot be undone.</div></Modal>}
  </div>);
}
