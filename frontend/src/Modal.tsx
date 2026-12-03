import { useState, type ReactNode } from "react";

export function Modal({ title, children, ok, okLabel = "OK", danger, cancel, wide }: { wide?: boolean; title: string; children?: ReactNode; ok: () => void; okLabel?: string; danger?: boolean; cancel: () => void }) {
  return (<><div className="scrim" style={{ zIndex: 20 }} onClick={cancel} /><div className="modal" style={wide ? { width: 520 } : undefined}><div style={{ fontWeight: 650, fontSize: 15, marginBottom: 10 }}>{title}</div>{children}
    <div style={{ display: "flex", gap: 8, justifyContent: "flex-end", marginTop: 16 }}><button className="btn" onClick={cancel}>Cancel</button><button className={"btn " + (danger ? "danger" : "primary")} onClick={ok}>{okLabel}</button></div></div></>);
}
export function InputModal({ title, initial = "", okLabel, submit, cancel }: { title: string; initial?: string; okLabel?: string; submit: (v: string) => void; cancel: () => void }) {
  const [v, setV] = useState(initial);
  return (<Modal title={title} ok={() => v.trim() && submit(v.trim())} okLabel={okLabel} cancel={cancel}><input className="input" autoFocus value={v} onChange={(e) => setV(e.target.value)} onKeyDown={(e) => e.key === "Enter" && v.trim() && submit(v.trim())} /></Modal>);
}
