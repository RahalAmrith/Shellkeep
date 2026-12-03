import { useEffect, useRef, useState } from "react";
import { Folder, File as FileIcon, ArrowUp, RefreshCw, Home, Laptop, Cloud, Download, Upload, FolderPlus, Pencil, Trash2, Link2 } from "lucide-react";
import { SftpConn, api, errMsg, Events, type Entry, type Host, type Hop, type Prompt } from "./api";
import { ConnectCard } from "./Terminal";
import { Modal, InputModal } from "./Modal";
import { fmtSize, fmtDate } from "./consts";

type PaneState = { path: string; entries: Entry[]; sel: Set<string>; err: string; loading: boolean };
const empty = (): PaneState => ({ path: "", entries: [], sel: new Set(), err: "", loading: false });
type Xfer = { id: number; name: string; dir: "down" | "up"; bytes: number; total: number; state: "run" | "done" | "error"; err?: string };
const join = (a: string, b: string, sep = "/") => (a.endsWith(sep) ? a + b : a + sep + b);

function Pane({ side, dropId, hint, onDown, title, icon, st, onOpen, onUp, onHome, onRefresh, onGo, onSel, actions }: { side: "L" | "R"; dropId?: string; hint: boolean; onDown: (e: React.MouseEvent, name: string) => void; title: string; icon: React.ReactNode; st: PaneState; onOpen: (e: Entry) => void; onUp: () => void; onHome: () => void; onRefresh: () => void; onGo: (p: string) => void; onSel: (n: string, multi: boolean) => void; actions?: React.ReactNode }) {
  const [edit, setEdit] = useState<string | null>(null);
  return (<div className={"pane" + (hint ? " drophint" : "")} data-pane={side} {...(dropId ? { "data-file-drop-target": "", id: dropId } : {})}>
    <div className="ptool"><span className="btn" style={{ height: 30, pointerEvents: "none" }}>{icon} {title}</span>
      <button className="iconbtn" title="Up" onClick={onUp}><ArrowUp size={15} /></button><button className="iconbtn" title="Home" onClick={onHome}><Home size={15} /></button>
      {edit === null ? <div className="path" onClick={() => setEdit(st.path)} title="Click to edit path"><b>{st.path || "…"}</b></div>
        : <input className="input path-in" autoFocus value={edit} onChange={(e) => setEdit(e.target.value)} onBlur={() => setEdit(null)} onKeyDown={(e) => { if (e.key === "Enter") { onGo(edit); setEdit(null); } if (e.key === "Escape") setEdit(null); }} />}
      <button className="iconbtn" title="Refresh" onClick={onRefresh}><RefreshCw size={15} className={st.loading ? "spin" : ""} /></button></div>
    {actions && <div className="pact">{actions}</div>}
    <div className="ft">
      <div className="row h"><span>Name</span><span>Size</span><span>Modified</span><span>Mode</span></div>
      {st.err && <div className="errbox" style={{ margin: 12 }}>{st.err}</div>}
      {st.entries.map((e) => <div className={"row" + (st.sel.has(e.name) ? " sel" : "")} key={e.name} data-dir={e.isDir ? e.name : undefined} onMouseDown={(ev) => onDown(ev, e.name)} onClick={(ev) => onSel(e.name, ev.metaKey || ev.ctrlKey)} onDoubleClick={() => onOpen(e)}>
        <span className="n">{e.isDir ? <Folder size={15} color="var(--accent)" /> : e.isLink ? <Link2 size={15} color="var(--muted)" /> : <FileIcon size={15} color="var(--muted)" />}{e.name}</span>
        <span className="m">{e.isDir ? "" : fmtSize(e.size)}</span><span className="m">{fmtDate(e.modTime)}</span><span className="m">{e.mode}</span></div>)}
      {!st.err && !st.loading && st.entries.length === 0 && <div className="empty">Empty folder</div>}
    </div></div>);
}

export function SftpView({ host, editHost }: { host: Host; editHost: () => void }) {
  const conn = useRef<SftpConn | null>(null);
  const [phase, setPhase] = useState<"connecting" | "ready" | "error">("connecting");
  const [hops, setHops] = useState<Hop[]>([]); const [prompt, setPrompt] = useState<Prompt | null>(null); const [err, setErr] = useState(""); const [attempt, setAttempt] = useState(0);
  const [L, setL] = useState<PaneState>(empty()); const [R, setR] = useState<PaneState>(empty());
  const [xf, setXf] = useState<Xfer[]>([]); const [modal, setModal] = useState<null | { kind: "mkdir" | "rename" | "delete"; side: "L" | "R" }>(null);
  const home = useRef({ L: "", R: "" });

  const listLocal = async (p: string) => { setL((s) => ({ ...s, loading: true, err: "" })); try { const r = await api.localList(p); setL({ path: r.path, entries: r.entries, sel: new Set(), err: "", loading: false }); } catch (e) { setL((s) => ({ ...s, loading: false, err: errMsg(e) })); } };
  const listRemote = async (p: string) => { if (!conn.current) return; setR((s) => ({ ...s, loading: true, err: "" })); try { const r = await conn.current.req("list", p); setR({ path: r.path, entries: r.entries, sel: new Set(), err: "", loading: false }); } catch (e) { setR((s) => ({ ...s, loading: false, err: errMsg(e) })); } };

  useEffect(() => {
    setPhase("connecting"); setHops([]); setErr(""); setPrompt(null); setR(empty());
    api.localHome().then((h) => { home.current.L = h; listLocal(h); });
    const c = new SftpConn(host.id, { status: (s) => {
      if (s.t === "hop") setHops((h) => { const x = [...h]; x[s.hop.hop] = s.hop; return x; });
      else if (s.t === "prompt") setPrompt(s.prompt);
      else if (s.t === "ready") { setPhase("ready"); setPrompt(null); home.current.R = s.home; listRemote(s.home); }
      else if (s.t === "error") { setErr(s.msg); setPhase("error"); setPrompt(null); }
    } });
    c.onProgress = (p) => setXf((x) => x.map((t) => (t.id === p.id ? { ...t, bytes: p.bytes, total: p.total } : t)));
    conn.current = c;
    return () => { c.close(); };
  }, [host.id, attempt]);

  const sel = (side: "L" | "R") => (n: string, multi: boolean) => (side === "L" ? setL : setR)((s) => { const x = new Set(multi ? s.sel : []); x.has(n) && multi ? x.delete(n) : x.add(n); return { ...s, sel: x }; });
  const run = (name: string, dir: "down" | "up", p: Promise<any> & { id: number }, after: () => void) => {
    setXf((x) => [{ id: p.id, name, dir, bytes: 0, total: 0, state: "run" }, ...x]);
    p.then(() => { setXf((x) => x.map((t) => (t.id === p.id ? { ...t, state: "done", bytes: t.total } : t))); after(); }).catch((e) => setXf((x) => x.map((t) => (t.id === p.id ? { ...t, state: "error", err: errMsg(e) } : t))));
  };
  const download = (names = [...R.sel], destDir = L.path) => names.forEach((n) => run(n, "down", conn.current!.req("get", join(R.path, n), destDir), () => listLocal(L.path)));
  const upload = (names = [...L.sel], destDir = R.path) => names.forEach((n) => run(n, "up", conn.current!.req("put", join(L.path, n), destDir), () => listRemote(R.path)));
  const uploadPaths = (paths: string[], destDir = R.path) => paths.forEach((p) => run(p.split("/").pop() || p, "up", conn.current!.req("put", p, destDir), () => listRemote(R.path)));
  const actions = useRef({ download, upload, uploadPaths }); actions.current = { download, upload, uploadPaths };
  const [drag, setDrag] = useState<null | { side: "L" | "R"; names: string[]; x: number; y: number; over: "L" | "R" | null }>(null);
  const stRef = useRef({ L, R }); stRef.current = { L, R };
  const rowDown = (side: "L" | "R") => (e: React.MouseEvent, name: string) => {
    if (e.button !== 0 || e.metaKey || e.ctrlKey) return;
    const sx = e.clientX, sy = e.clientY; let started = false;
    const move = (ev: MouseEvent) => {
      if (!started && Math.hypot(ev.clientX - sx, ev.clientY - sy) < 6) return;
      if (!started) { started = true; const cur = side === "L" ? stRef.current.L : stRef.current.R; const names = cur.sel.has(name) ? [...cur.sel] : [name]; (side === "L" ? setL : setR)((s) => ({ ...s, sel: new Set(names) })); setDrag({ side, names, x: ev.clientX, y: ev.clientY, over: null }); return; }
      const el = document.elementFromPoint(ev.clientX, ev.clientY)?.closest("[data-pane]") as HTMLElement | null;
      setDrag((d) => d && { ...d, x: ev.clientX, y: ev.clientY, over: (el?.dataset.pane as "L" | "R") ?? null });
    };
    const up = (ev: MouseEvent) => {
      window.removeEventListener("mousemove", move); window.removeEventListener("mouseup", up);
      if (!started) return;
      setDrag(null);
      const under = document.elementFromPoint(ev.clientX, ev.clientY);
      const target = under?.closest("[data-pane]") as HTMLElement | null; if (!target || target.dataset.pane === side) return;
      const dirRow = (under?.closest(".row[data-dir]") as HTMLElement | null)?.dataset.dir;
      const cur = side === "L" ? stRef.current.L : stRef.current.R; const names = cur.sel.has(name) ? [...cur.sel] : [name];
      if (side === "L") actions.current.upload(names, dirRow && dirRow !== ".." ? join(stRef.current.R.path, dirRow) : stRef.current.R.path);
      else actions.current.download(names, dirRow && dirRow !== ".." ? join(stRef.current.L.path, dirRow) : stRef.current.L.path);
    };
    window.addEventListener("mousemove", move); window.addEventListener("mouseup", up);
  };
  // files dropped from Finder onto the remote pane
  const dropId = "sftp-remote-" + host.id;
  useEffect(() => {
    const off = Events.On("files-dropped", (ev: any) => { const d = ev.data?.[0] ?? ev.data; if (d?.target === dropId && Array.isArray(d.files)) actions.current.uploadPaths(d.files); });
    return () => { off && off(); };
  }, [dropId]);
  const first = (s: PaneState) => [...s.sel][0];
  const doModal = async (v?: string) => {
    const m = modal!; setModal(null);
    try {
      if (m.side === "R") {
        if (m.kind === "mkdir") await conn.current!.req("mkdir", join(R.path, v!));
        if (m.kind === "rename") await conn.current!.req("rename", join(R.path, first(R)), join(R.path, v!));
        if (m.kind === "delete") for (const n of R.sel) await conn.current!.req("remove", join(R.path, n));
        listRemote(R.path);
      }
    } catch (e) { setR((s) => ({ ...s, err: errMsg(e) })); }
  };
  const parentOf = (p: string) => p.replace(/\/[^/]+\/?$/, "") || "/";
  const reply = (a: boolean, v: string) => { if (prompt) conn.current?.reply({ id: prompt.id, accept: a, value: v }); setPrompt(null); };

  if (phase !== "ready") return <ConnectCard title={host.label + " (SFTP)"} hops={hops} prompt={prompt} reply={reply} error={phase === "error" ? err : ""} retry={() => setAttempt((a) => a + 1)} edit={editHost} />;
  const acts = (side: "L" | "R") => (<>
    {side === "R" ? <><button className="btn sm" disabled={!R.sel.size} onClick={() => download()}><Download size={13} /> Download</button><button className="btn sm" onClick={() => setModal({ kind: "mkdir", side })}><FolderPlus size={13} /> New folder</button>
      <button className="btn sm" disabled={R.sel.size !== 1} onClick={() => setModal({ kind: "rename", side })}><Pencil size={13} /> Rename</button><button className="btn sm" disabled={!R.sel.size} onClick={() => setModal({ kind: "delete", side })}><Trash2 size={13} /> Delete</button></>
      : <button className="btn sm" disabled={!L.sel.size} onClick={() => upload()}><Upload size={13} /> Upload</button>}</>);
  return (<div className="sftp"><div className="panes">
    <Pane side="L" hint={drag?.over === "L" && drag.side === "R"} onDown={rowDown("L")} title="Local" icon={<Laptop size={14} />} st={L} onOpen={(e) => e.isDir && listLocal(join(L.path, e.name))} onUp={() => listLocal(parentOf(L.path))} onHome={() => listLocal(home.current.L)} onRefresh={() => listLocal(L.path)} onGo={listLocal} onSel={sel("L")} actions={acts("L")} />
    <Pane side="R" dropId={dropId} hint={drag?.over === "R" && drag.side === "L"} onDown={rowDown("R")} title={host.label} icon={<Cloud size={14} />} st={R} onOpen={(e) => e.isDir && listRemote(join(R.path, e.name))} onUp={() => listRemote(parentOf(R.path))} onHome={() => listRemote(home.current.R)} onRefresh={() => listRemote(R.path)} onGo={listRemote} onSel={sel("R")} actions={acts("R")} />
  </div>
    {drag && <div className="ghost" style={{ left: drag.x + 12, top: drag.y + 12 }}>{drag.names.length === 1 ? drag.names[0] : drag.names.length + " items"}{drag.over && drag.over !== drag.side ? (drag.side === "L" ? " → upload" : " → download") : ""}</div>}
    {xf.length > 0 && <div className="drawer">{xf.slice(0, 4).map((t) => <div key={t.id} style={{ marginBottom: 6 }}><div style={{ display: "flex", gap: 8, alignItems: "center" }}>{t.dir === "down" ? <Download size={14} color="var(--accent)" /> : <Upload size={14} color="var(--accent)" />}<b>{t.name}</b>
      <span style={{ color: t.state === "error" ? "var(--err)" : "var(--muted)" }}>{t.state === "error" ? t.err : t.state === "done" ? "done" : `${fmtSize(t.bytes)} / ${fmtSize(t.total)}`}</span></div>
      {t.state === "run" && <div className="bar"><i style={{ width: (t.total ? (t.bytes / t.total) * 100 : 0) + "%" }} /></div>}</div>)}</div>}
    {modal?.kind === "mkdir" && <InputModal title="New folder" okLabel="Create" submit={doModal} cancel={() => setModal(null)} />}
    {modal?.kind === "rename" && <InputModal title="Rename" initial={first(R)} okLabel="Rename" submit={doModal} cancel={() => setModal(null)} />}
    {modal?.kind === "delete" && <Modal title={`Delete ${R.sel.size} item(s)?`} ok={() => doModal()} okLabel="Delete" danger cancel={() => setModal(null)}><div style={{ color: "var(--muted)" }}>{[...R.sel].join(", ")}<br />This cannot be undone.</div></Modal>}
  </div>);
}
