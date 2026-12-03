import { useEffect, useMemo, useState } from "react";
import { Play, Plus, Pencil, Trash2, Search, AlertTriangle, CornerDownLeft, X } from "lucide-react";
import { api, errMsg, type Snippet } from "./api";
import { Modal } from "./Modal";

// {{name}} or {{name|default}}
export const VAR_RE = /\{\{\s*([a-zA-Z_][\w-]*)\s*(?:\|([^}]*))?\}\}/g;
export function varsOf(body: string) {
  const seen = new Map<string, string>();
  for (const m of body.matchAll(VAR_RE)) if (!seen.has(m[1])) seen.set(m[1], (m[2] ?? "").trim());
  return [...seen].map(([name, def]) => ({ name, def }));
}
export const fill = (body: string, vals: Record<string, string>) => body.replace(VAR_RE, (_, n, d) => (vals[n] ?? d ?? "").toString());
// Reject values that could break out of the intended command (newlines / control chars).
export const safeVal = (v: string) => !/[\x00-\x08\x0a-\x1f\x7f]/.test(v);

export function SnippetEditor({ sn, done, close }: { sn: Snippet | null; done: () => void; close: () => void }) {
  const [name, setName] = useState(sn?.name ?? ""); const [body, setBody] = useState(sn?.body ?? ""); const [tags, setTags] = useState((sn?.tags ?? []).join(", ")); const [err, setErr] = useState("");
  const save = async () => { try { await api.saveSnippet({ id: sn?.id ?? "", name, body, tags: tags.split(",").map((t) => t.trim()).filter(Boolean) }); done(); } catch (e) { setErr(errMsg(e)); } };
  return (<Modal title={sn ? "Edit snippet" : "New snippet"} ok={save} okLabel="Save" cancel={close} wide>
    <div className="field"><label>Name</label><input className="input" autoFocus value={name} onChange={(e) => setName(e.target.value)} /></div>
    <div className="field"><label>Command(s) — use {"{{variable}}"} or {"{{variable|default}}"} for inputs</label><textarea className="input code" rows={6} value={body} onChange={(e) => setBody(e.target.value)} spellCheck={false} /></div>
    <div className="field"><label>Tags</label><input className="input" value={tags} onChange={(e) => setTags(e.target.value)} placeholder="system, logs" /></div>
    {err && <div className="errbox">{err}</div>}
  </Modal>);
}

type Run = { sn: Snippet; insertOnly: boolean };
export function SnippetPanel({ run: send, close }: { run: (text: string, enter: boolean) => boolean; close: () => void }) {
  const [list, setList] = useState<Snippet[]>([]); const [q, setQ] = useState("");
  const [pending, setPending] = useState<Run | null>(null); const [vals, setVals] = useState<Record<string, string>>({}); const [edit, setEdit] = useState<Snippet | null | undefined>(undefined);
  const [flash, setFlash] = useState("");
  const load = () => api.snippets().then(setList);
  useEffect(() => { load(); }, []);
  const shown = useMemo(() => list.filter((s) => (s.name + s.body + s.tags.join()).toLowerCase().includes(q.toLowerCase())), [list, q]);

  const exec = (r: Run, v: Record<string, string>) => {
    const text = fill(r.sn.body, v);
    const ok = send(text, !r.insertOnly);
    setFlash(ok ? (r.insertOnly ? `Inserted “${r.sn.name}”` : `Ran “${r.sn.name}”`) : "No active terminal — click a terminal pane first");
    setTimeout(() => setFlash(""), 2500);
  };
  const start = (sn: Snippet, insertOnly: boolean) => {
    const vs = varsOf(sn.body);
    if (vs.length || (sn.danger.length && !insertOnly)) { setVals(Object.fromEntries(vs.map((v) => [v.name, v.def]))); setPending({ sn, insertOnly }); }
    else exec({ sn, insertOnly }, {});
  };
  const pv = pending ? varsOf(pending.sn.body) : [];
  const badVal = pv.some((v) => !safeVal(vals[v.name] ?? ""));
  return (<aside className="snip">
    <div style={{ display: "flex", alignItems: "center", gap: 8, marginBottom: 10 }}><b style={{ fontSize: 14 }}>Snippets</b><span className="spacer" />
      <button className="iconbtn" title="New snippet" onClick={() => setEdit(null)}><Plus size={16} /></button><button className="iconbtn" title="Close" onClick={close}><X size={16} /></button></div>
    <div className="search" style={{ height: 34, marginBottom: 10 }}><Search size={14} /><input placeholder="Search…" value={q} onChange={(e) => setQ(e.target.value)} /></div>
    <div style={{ color: "var(--muted)", fontSize: 11.5, marginBottom: 8 }}>Click = run in the active terminal · ⇧-click or <CornerDownLeft size={11} style={{ verticalAlign: -1 }} /> = insert without Enter</div>
    {shown.map((s) => <div className="it" key={s.id}>
      <button className="runrow" onClick={(e) => start(s, e.shiftKey)} title="Run in active terminal">
        <Play size={13} color="var(--accent)" /><b>{s.name}</b>{s.danger.length > 0 && <AlertTriangle size={13} color="var(--warn)" />}</button>
      <code>{s.body.length > 90 ? s.body.slice(0, 90) + "…" : s.body}</code>
      <div className="itact"><button className="iconbtn" title="Insert only" onClick={() => start(s, true)}><CornerDownLeft size={13} /></button><button className="iconbtn" title="Edit" onClick={() => setEdit(s)}><Pencil size={13} /></button>
        <button className="iconbtn" title="Delete" onClick={() => api.deleteSnippet(s.id).then(load)}><Trash2 size={13} /></button></div></div>)}
    {shown.length === 0 && <div className="empty" style={{ padding: 20 }}>No snippets{q ? " match" : " yet"}.</div>}
    {flash && <div className="flash">{flash}</div>}
    {pending && <Modal title={pending.sn.name} okLabel={pending.insertOnly ? "Insert" : "Run"} danger={pending.sn.danger.length > 0} ok={() => { if (!badVal) { exec(pending, vals); setPending(null); } }} cancel={() => setPending(null)}>
      {pending.sn.danger.length > 0 && <div className="errbox" style={{ marginTop: 0, marginBottom: 12 }}><b>Potentially dangerous:</b> {pending.sn.danger.join("; ")}.</div>}
      {pv.map((v, i) => <div className="field" key={v.name}><label>{v.name}</label><input className="input" autoFocus={i === 0} value={vals[v.name] ?? ""} onChange={(e) => setVals({ ...vals, [v.name]: e.target.value })} /></div>)}
      {badVal && <div className="errbox">Values cannot contain newlines or control characters.</div>}
      <div className="fp" style={{ marginTop: 8 }}>{fill(pending.sn.body, vals)}</div>
    </Modal>}
    {edit !== undefined && <SnippetEditor sn={edit} done={() => { setEdit(undefined); load(); }} close={() => setEdit(undefined)} />}
  </aside>);
}

export function SnippetsPage() {
  const [list, setList] = useState<Snippet[]>([]); const [edit, setEdit] = useState<Snippet | null | undefined>(undefined);
  const load = () => api.snippets().then(setList); useEffect(() => { load(); }, []);
  return (<div className="vault"><div className="toolbar"><h3 className="sec" style={{ margin: 0, flex: 1 }}>Snippets · {list.length}</h3><button className="btn primary" onClick={() => setEdit(null)}><Plus size={16} /> NEW SNIPPET</button></div>
    <div className="grid">{list.map((s) => <div className="card" key={s.id} style={{ display: "block", ["--c" as string]: s.danger.length ? "var(--warn)" : "var(--accent)" }}>
      <div style={{ display: "flex", alignItems: "center", gap: 8 }}><b>{s.name}</b>{s.danger.length > 0 && <span className="badge" style={{ color: "var(--warn)" }}>confirm</span>}<span className="spacer" />
        <button className="iconbtn" onClick={() => setEdit(s)}><Pencil size={14} /></button><button className="iconbtn" onClick={() => api.deleteSnippet(s.id).then(load)}><Trash2 size={14} /></button></div>
      <code className="snipcode">{s.body}</code><div style={{ marginTop: 6 }}>{s.tags.map((t) => <span className="chip" key={t} style={{ marginRight: 6 }}>#{t}</span>)}</div></div>)}</div>
    <div style={{ color: "var(--muted)", fontSize: 12 }}>Open a terminal and use the Snippets button to run these in the active pane.</div>
    {edit !== undefined && <SnippetEditor sn={edit} done={() => { setEdit(undefined); load(); }} close={() => setEdit(undefined)} />}</div>);
}
