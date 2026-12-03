import { useEffect, useState } from "react";
import { Plus, Play, Square, Trash2, Pencil, ArrowRight } from "lucide-react";
import { api, errMsg, type Forward, type Host } from "./api";
import { Modal } from "./Modal";
import { fmtSize } from "./consts";

const KIND: Record<string, string> = { L: "Local", R: "Remote", D: "Dynamic (SOCKS5)" };

function Editor({ f, hosts, done, close }: { f: Forward | null; hosts: Host[]; done: () => void; close: () => void }) {
  const [v, setV] = useState({ id: f?.id ?? "", name: f?.name ?? "", kind: f?.kind ?? "L", hostId: f?.hostId ?? hosts[0]?.id ?? "", bindAddr: f?.bindAddr ?? "127.0.0.1", bindPort: f?.bindPort ?? 8080, destHost: f?.destHost ?? "localhost", destPort: f?.destPort ?? 80 });
  const [err, setErr] = useState("");
  const num = (k: "bindPort" | "destPort") => (e: React.ChangeEvent<HTMLInputElement>) => setV({ ...v, [k]: parseInt(e.target.value) || 0 });
  const save = async () => { try { await api.saveForward(v); done(); } catch (e) { setErr(errMsg(e)); } };
  return (<Modal title={f ? "Edit forward" : "New port forward"} ok={save} okLabel="Save" cancel={close} wide>
    <div className="field"><label>Name</label><input className="input" autoFocus value={v.name} onChange={(e) => setV({ ...v, name: e.target.value })} placeholder="e.g. prod database" /></div>
    <div className="field"><label>Type</label><div className="seg">{(["L", "R", "D"] as const).map((k) => <button key={k} className={v.kind === k ? "on" : ""} onClick={() => setV({ ...v, kind: k })}>{KIND[k]}</button>)}</div></div>
    <div className="field"><label>Through host</label><select className="input" value={v.hostId} onChange={(e) => setV({ ...v, hostId: e.target.value })}>{hosts.map((h) => <option key={h.id} value={h.id}>{h.label}</option>)}</select></div>
    <div style={{ display: "grid", gridTemplateColumns: "1fr 100px", gap: 10 }}>
      <div className="field"><label>{v.kind === "R" ? "Remote bind address" : "Local bind address"}</label><input className="input" value={v.bindAddr} onChange={(e) => setV({ ...v, bindAddr: e.target.value })} /></div>
      <div className="field"><label>Port</label><input className="input" value={v.bindPort || ""} onChange={num("bindPort")} /></div></div>
    {v.bindAddr !== "127.0.0.1" && v.bindAddr !== "localhost" && v.kind !== "R" && <div className="errbox" style={{ marginTop: 0, marginBottom: 12 }}>Binding to {v.bindAddr} exposes this tunnel to other machines on your network.</div>}
    {v.kind !== "D" && <div style={{ display: "grid", gridTemplateColumns: "1fr 100px", gap: 10 }}>
      <div className="field"><label>{v.kind === "R" ? "Local destination host" : "Destination host (as seen from the SSH server)"}</label><input className="input" value={v.destHost} onChange={(e) => setV({ ...v, destHost: e.target.value })} /></div>
      <div className="field"><label>Port</label><input className="input" value={v.destPort || ""} onChange={num("destPort")} /></div></div>}
    {err && <div className="errbox">{err}</div>}
  </Modal>);
}

export function ForwardsPage({ hosts }: { hosts: Host[] }) {
  const [list, setList] = useState<Forward[]>([]); const [edit, setEdit] = useState<Forward | null | undefined>(undefined); const [err, setErr] = useState("");
  const load = () => api.forwards().then(setList);
  useEffect(() => { load(); const t = setInterval(load, 1500); return () => clearInterval(t); }, []);
  const act = async (f: () => Promise<void>) => { setErr(""); try { await f(); } catch (e) { setErr(errMsg(e)); } load(); };
  const hostName = (id: string) => hosts.find((h) => h.id === id)?.label ?? "?";
  return (<div className="vault"><div className="toolbar"><h3 className="sec" style={{ margin: 0, flex: 1 }}>Port forwarding · {list.length}</h3><button className="btn primary" disabled={!hosts.length} onClick={() => setEdit(null)}><Plus size={16} /> NEW FORWARD</button></div>
    {err && <div className="errbox" style={{ marginTop: 0, marginBottom: 14 }}>{err}</div>}
    {!hosts.length && <div className="empty">Add a host first.</div>}
    {hosts.length > 0 && list.length === 0 && <div className="empty">No port forwards yet.<br />Local forwards expose a remote service on your machine; Dynamic gives you a SOCKS5 proxy through the host.</div>}
    <div className="grid" style={{ gridTemplateColumns: "repeat(auto-fill,minmax(380px,1fr))" }}>{list.map((f) => <div className="card" key={f.id} style={{ display: "block", ["--c" as string]: f.state === "running" ? "var(--ok)" : f.state === "error" ? "var(--err)" : "var(--muted)" }}>
      <div style={{ display: "flex", alignItems: "center", gap: 8 }}><span className="sdot" style={{ background: f.state === "running" ? "var(--ok)" : f.state === "error" ? "var(--err)" : "var(--muted)", marginRight: 0 }} /><b>{f.name}</b><span className="badge">{KIND[f.kind]}</span><span className="spacer" />
        {f.state === "running" || f.state === "starting" ? <button className="btn sm" onClick={() => act(() => api.stopForward(f.id))}><Square size={12} /> Stop</button> : <button className="btn sm primary" onClick={() => act(() => api.startForward(f.id))}><Play size={12} /> Start</button>}
        <button className="iconbtn" onClick={() => setEdit(f)}><Pencil size={14} /></button><button className="iconbtn" onClick={() => act(() => api.deleteForward(f.id))}><Trash2 size={14} /></button></div>
      <div style={{ color: "var(--muted)", marginTop: 8, fontFamily: "ui-monospace,Menlo,monospace", fontSize: 12 }}>{f.bindAddr}:{f.bindPort} <ArrowRight size={11} style={{ verticalAlign: -1 }} /> {f.kind === "D" ? "SOCKS5 via " + hostName(f.hostId) : `${hostName(f.hostId)} → ${f.destHost}:${f.destPort}`}</div>
      {f.state === "running" && <div style={{ color: "var(--muted)", fontSize: 12, marginTop: 6 }}>{f.conns} connection{f.conns === 1 ? "" : "s"} · ↑ {fmtSize(f.bytesOut)} ↓ {fmtSize(f.bytesIn)}</div>}
      {f.state === "error" && <div className="errbox" style={{ marginTop: 8 }}>{f.err}</div>}</div>)}</div>
    {edit !== undefined && <Editor f={edit} hosts={hosts} done={() => { setEdit(undefined); load(); }} close={() => setEdit(undefined)} />}</div>);
}
