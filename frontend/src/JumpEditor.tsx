import { useState } from "react";
import { X, ArrowUp, ArrowDown, Plus } from "lucide-react";
import type { Host } from "./api";

export function JumpEditor({ value, onChange, hosts, excludeId }: { value: string[]; onChange: (v: string[]) => void; hosts: Host[]; excludeId?: string }) {
  const [pick, setPick] = useState(false);
  const byId = (id: string) => hosts.find((h) => h.id === id);
  const candidates = hosts.filter((h) => h.id !== excludeId && !value.includes(h.id));
  const move = (i: number, d: number) => { const j = [...value]; const t = j[i]; j[i] = j[i + d]; j[i + d] = t; onChange(j); };
  return (<>
    <div style={{ color: "var(--muted)", fontSize: 12, marginBottom: 8 }}>{value.length ? "Connects through these hosts, in order." : "No jump hosts."}</div>
    {value.map((id, i) => { const h = byId(id); return (
      <div className="hop" key={id}><span className="badge">{i + 1}</span><span className="tile" style={{ ["--c" as string]: h?.color, width: 26, height: 26, borderRadius: 7 }} /> <b style={{ fontWeight: 600 }}>{h?.label ?? "(deleted host)"}</b>
        <span style={{ marginLeft: "auto", display: "flex", gap: 2 }}>
          <button className="iconbtn" style={{ width: 24, height: 24 }} disabled={i === 0} onClick={() => move(i, -1)}><ArrowUp size={13} /></button>
          <button className="iconbtn" style={{ width: 24, height: 24 }} disabled={i === value.length - 1} onClick={() => move(i, 1)}><ArrowDown size={13} /></button>
          <button className="iconbtn" style={{ width: 24, height: 24 }} title="Remove hop" onClick={() => onChange(value.filter((x) => x !== id))}><X size={13} /></button></span></div>); })}
    {candidates.length > 0 ? <>
      <button className="btn" style={{ width: "100%", justifyContent: "center" }} onClick={() => setPick(!pick)}><Plus size={14} /> Add jump host</button>
      {pick && <div className="picklist">{candidates.map((h) => <button key={h.id} className="pickrow" onClick={() => { onChange([...value, h.id]); setPick(false); }}><span className="tile" style={{ ["--c" as string]: h.color, width: 22, height: 22, borderRadius: 6 }} /><b style={{ fontWeight: 600 }}>{h.label}</b><span style={{ color: "var(--muted)", marginLeft: "auto" }}>{h.addr}</span></button>)}</div>}</>
      : <div className="note">{hosts.length > 1 || value.length ? "No more hosts to add." : "Save other hosts first to use them as jump hosts."}</div>}
  </>);
}
