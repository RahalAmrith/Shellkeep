import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { Palette, Check, Loader2, ArrowRight, Laptop, AlertTriangle, ShieldAlert, FolderOpen, RotateCw, Pencil, Columns2, Rows2, X, Code2, Radio, Check as CheckIcon, Search, Boxes } from "lucide-react";
import { api, type Host, type Hop, type Prompt } from "./api";
import type { TermSession } from "./sessions";
import { SCHEMES, SCHEME_IDS } from "./themes";
import { useSettings, setSettings } from "./prefs";
import { hostIcon } from "./hostIcons";

export const schemeFor = (id: string, appTheme: string) => (id === "auto" ? SCHEMES[appTheme === "light" ? "app-light" : "app-dark"] : SCHEMES[id] ?? SCHEMES["app-dark"]).t;

export function PromptCard({ p, reply }: { p: Prompt; reply: (accept: boolean, value: string) => void }) {
  const [v, setV] = useState("");
  const secret = p.kind === "password" || p.kind === "passphrase";
  const bad = p.kind === "hostkey-changed";
  return (<div className={"pcard" + (bad ? " bad" : "")}>
    <div style={{ display: "flex", gap: 10, alignItems: "center", fontWeight: 650 }}>{bad ? <ShieldAlert size={18} color="var(--err)" /> : <AlertTriangle size={18} color="var(--warn)" />}
      {p.kind === "hostkey" ? "Unknown host key" : bad ? "HOST KEY CHANGED" : p.kind === "passphrase" ? "Key passphrase required" : "Authentication required"}</div>
    <div style={{ color: "var(--muted)", margin: "8px 0" }}>{p.text}</div>
    {p.fp && <div className="fp"><div><small>{p.keyType}</small></div>{p.fp}{p.oldFp && <div style={{ color: "var(--muted)" }}>previously: {p.oldFp}</div>}</div>}
    {secret && <input className="input" type="password" autoFocus value={v} onChange={(e) => setV(e.target.value)} onKeyDown={(e) => e.key === "Enter" && reply(true, v)} style={{ margin: "10px 0" }} />}
    <div style={{ display: "flex", gap: 8, justifyContent: "flex-end", marginTop: 10 }}>
      {bad ? <button className="btn primary" onClick={() => reply(false, "")}>Close</button> : <><button className="btn" onClick={() => reply(false, "")}>Cancel</button><button className="btn primary" onClick={() => reply(true, v)}>{p.kind === "hostkey" ? "Trust & continue" : "Continue"}</button></>}
    </div>
  </div>);
}

export function ConnectCard({ title, hops, prompt, reply, error, retry, edit }: { title: string; hops: Hop[]; prompt: Prompt | null; reply: (a: boolean, v: string) => void; error: string; retry: () => void; edit: () => void }) {
  return (<div className="center"><div className="cc">
    <div style={{ fontSize: 17, fontWeight: 650 }}>{error ? "Connection failed" : `Connecting to ${title}`}</div>
    <div className="chain">
      <div className="node"><Laptop size={16} /> This computer</div>
      {hops.map((h) => (<span key={h.hop} style={{ display: "contents" }}><ArrowRight size={14} className="arrow" /><div className="node">{h.state === "ok" ? <Check size={15} color="var(--ok)" /> : h.state === "error" ? <AlertTriangle size={15} color="var(--err)" /> : <Loader2 size={15} className="spin" />}<span>{h.name}</span><small>{h.ms ? h.ms + " ms" : ""}</small></div></span>))}
    </div>
    {prompt && <PromptCard p={prompt} reply={reply} />}
    {error && <><div className="errbox">{error}</div><div style={{ display: "flex", gap: 8, marginTop: 14 }}><button className="btn primary" onClick={retry}><RotateCw size={14} /> Retry</button><button className="btn" onClick={edit}><Pencil size={14} /> Edit host</button></div></>}
  </div></div>);
}

export type PaneApi = { input: (s: string) => void; focus: () => void };
export type PaneProps = {
  session: TermSession; hosts: Host[]; theme: string; active: boolean; multi: boolean; snipOpen: boolean; broadcast: boolean;
  onActivate: () => void;
  split: (dir: "h" | "v", hostId: string) => void; closePane: () => void; toggleSnip: () => void; toggleBroadcast: () => void; openSftp: () => void; openKube: () => void; editHost: () => void;
};

function SplitMenu({ hosts, current, dir, pick, close }: { hosts: Host[]; current: Host; dir: "h" | "v"; pick: (hostId: string) => void; close: () => void }) {
  const [q, setQ] = useState(""); const anchor = useRef<HTMLSpanElement>(null); const [pos, setPos] = useState<{ left: number; top: number } | null>(null);
  useEffect(() => { const r = anchor.current?.parentElement?.getBoundingClientRect(); if (r) setPos({ left: Math.max(8, Math.min(r.left, window.innerWidth - 296)), top: r.bottom + 6 }); }, []);
  const list = hosts.filter((h) => h.id !== current.id && (h.label + h.addr).toLowerCase().includes(q.toLowerCase()));
  return (<><span ref={anchor} /><div style={{ position: "fixed", inset: 0, zIndex: 30 }} onClick={close} />
    {pos && <div className="palmenu" style={{ width: 280, position: "fixed", left: pos.left, top: pos.top, right: "auto" }}>
      <div style={{ padding: "4px 8px 6px", color: "var(--muted)", fontSize: 11.5 }}>{dir === "h" ? "Split right with…" : "Split below with…"}</div>
      <button onClick={() => pick(current.id)}><span className="tile" style={{ ["--c" as string]: current.color, width: 20, height: 20 }}>{(() => { const I = hostIcon(current.icon); return <I size={13} />; })()}</span><b style={{ fontWeight: 600 }}>{current.label}</b><span style={{ color: "var(--muted)", marginLeft: "auto" }}>same host</span></button>
      {hosts.length > 7 && <div className="search" style={{ height: 30, margin: "6px 4px" }}><Search size={13} /><input autoFocus placeholder="Find host…" value={q} onChange={(e) => setQ(e.target.value)} /></div>}
      {list.map((h) => { const I = hostIcon(h.icon); return <button key={h.id} onClick={() => pick(h.id)}><span className="tile" style={{ ["--c" as string]: h.color, width: 20, height: 20 }}><I size={13} /></span><b style={{ fontWeight: 600 }}>{h.label}</b><span style={{ color: "var(--muted)", marginLeft: "auto" }}>{h.addr}</span></button>; })}
      {list.length === 0 && hosts.length > 1 && <div style={{ padding: 10, color: "var(--muted)" }}>No matching hosts.</div>}
    </div>}</>);
}

export function TermView(p: PaneProps) {
  const { session: s, theme } = p; const host = s.host;
  const settings = useSettings();
  useSyncExternalStore(s.subscribe, () => s.ver);
  const st = s.state;
  const box = useRef<HTMLDivElement>(null);
  const [pal, setPal] = useState(false); const [splitDir, setSplitDir] = useState<null | "h" | "v">(null);
  const [sug, setSug] = useState<{ list: string[]; sel: number; x: number; y: number } | null>(null);
  const sugRef = useRef(sug); sugRef.current = sug;
  const acRef = useRef(settings.autocomplete); acRef.current = settings.autocomplete;
  const sugTimer = useRef<number | undefined>(undefined);
  const scheme = schemeFor(settings.scheme, theme);

  const refreshSug = () => {
    window.clearTimeout(sugTimer.current);
    const { buf, valid } = s.line; const t = s.term;
    if (!acRef.current || !valid || buf.length < 2 || t.buffer.active.type === "alternate") { setSug(null); return; }
    sugTimer.current = window.setTimeout(async () => {
      try {
        const list = await api.suggest(host.id, buf);
        if (!list.length || s.line.buf !== buf) { setSug(null); return; }
        const scr = t.element?.querySelector(".xterm-screen") as HTMLElement | null; const w = scr ? scr.clientWidth / t.cols : 8, h = scr ? scr.clientHeight / t.rows : 17;
        setSug({ list, sel: 0, x: 12 + t.buffer.active.cursorX * w, y: 8 + (t.buffer.active.cursorY + 1) * h });
      } catch { setSug(null); }
    }, 70);
  };
  const accept = (cmd: string) => {
    const rest = cmd.slice(s.line.buf.length); if (!rest || !cmd.startsWith(s.line.buf)) return;
    s.conn?.input(rest); s.line.buf = cmd; s.tracker.buf = cmd; setSug(null);
  };
  // wire this view's UI hooks into the (long-lived) session, and mount its terminal element here
  useEffect(() => {
    s.lineHook = refreshSug;
    s.keyHook = (ev) => {
      const cur = sugRef.current;
      if (!cur || ev.type !== "keydown") return true;
      const k = ev.key, code = ev.code;
      const plain = !ev.shiftKey && !ev.metaKey && !ev.ctrlKey && !ev.altKey;
      if (((k === "ArrowRight" || k === "Right" || code === "ArrowRight" || k === "End" || k === "Tab") && plain)) { ev.preventDefault(); accept(cur.list[cur.sel]); return false; }
      const down = (ev.altKey && (k === "ArrowDown" || code === "ArrowDown")) || (ev.ctrlKey && (k === "n" || k === "N"));
      const up = (ev.altKey && (k === "ArrowUp" || code === "ArrowUp")) || (ev.ctrlKey && (k === "p" || k === "P"));
      if (down || up) { setSug({ ...cur, sel: (cur.sel + (down ? 1 : cur.list.length - 1)) % cur.list.length }); return false; }
      if (k === "Escape") { setSug(null); return false; }
      return true;
    };
    const el = box.current!;
    s.attach(el);
    const ro = new ResizeObserver(() => s.refit()); ro.observe(el);
    return () => { ro.disconnect(); s.lineHook = null; s.keyHook = null; s.detachIf(el); };
  }, [s]);
  useEffect(() => { s.setPrefs(scheme, settings.fontSize); }, [settings.scheme, settings.fontSize, theme]);
  useEffect(() => { if (st.phase === "ready" || st.phase === "closed") setTimeout(() => s.refit(), 0); }, [st.phase]);
  useEffect(() => { if (p.active) s.term.focus(); }, [p.active, s]);

  const live = st.phase === "ready" || st.phase === "closed";
  return (<div className={"term" + (p.active && p.multi ? " activepane" : "") + (p.broadcast ? " bcast" : "")} onMouseDown={p.onActivate} style={{ background: scheme.background }}>
    {!live && <ConnectCard title={host.label} hops={st.hops} prompt={st.prompt} reply={(a, v) => s.reply(a, v)} error={st.phase === "error" ? st.err : ""} retry={() => s.connect()} edit={p.editHost} />}
    <div className="thead" style={{ display: live ? "flex" : "none" }}>
      <span className="sdot" style={st.phase === "closed" ? { background: "var(--err)" } : {}} /><b>{host.label}</b>
      <span className="crumb">{host.jump.length || host.jumpMode === "inherit" ? "via jump · " : "direct · "}{host.user || "?"}@{host.addr}</span>
      <div className="right">{st.histErr && <span title={"Command history error: " + st.histErr} style={{ color: "var(--warn)", display: "inline-flex", alignItems: "center" }}><AlertTriangle size={15} /></span>}{st.phase === "closed" && <button className="btn" style={{ height: 28 }} onClick={() => s.connect()}><RotateCw size={13} /> Reconnect</button>}
        <div className="opt" style={{ position: "relative" }}><button className={"iconbtn" + (pal ? " on" : "")} title="Terminal colours" onClick={() => setPal(!pal)}><Palette size={16} /></button>
          {pal && <><div style={{ position: "fixed", inset: 0, zIndex: 30 }} onClick={() => setPal(false)} /><div className="palmenu">{["auto", ...SCHEME_IDS].map((id) => <button key={id} className={settings.scheme === id ? "on" : ""} onClick={() => { setSettings({ scheme: id }); setPal(false); }}>
            <span className="sw">{(id === "auto" ? [schemeFor("auto", theme)] : [SCHEMES[id].t]).map((x, i) => [x.background, x.red, x.green, x.blue].map((c, j) => <i key={i + "" + j} style={{ background: c }} />))}</span>{id === "auto" ? "Match app theme" : SCHEMES[id].name}</button>)}</div></>}</div>
        <button className={"iconbtn opt" + (p.snipOpen ? " on" : "")} title="Snippets" onClick={p.toggleSnip}><Code2 size={16} /></button>
        <div style={{ position: "relative" }}><button className={"iconbtn" + (splitDir === "h" ? " on" : "")} title="Split right…" onClick={() => setSplitDir(splitDir === "h" ? null : "h")}><Columns2 size={16} /></button>
          {splitDir === "h" && <SplitMenu hosts={p.hosts} current={host} dir="h" pick={(id) => { setSplitDir(null); p.split("h", id); }} close={() => setSplitDir(null)} />}</div>
        <div style={{ position: "relative" }}><button className={"iconbtn" + (splitDir === "v" ? " on" : "")} title="Split down…" onClick={() => setSplitDir(splitDir === "v" ? null : "v")}><Rows2 size={16} /></button>
          {splitDir === "v" && <SplitMenu hosts={p.hosts} current={host} dir="v" pick={(id) => { setSplitDir(null); p.split("v", id); }} close={() => setSplitDir(null)} />}</div>
        {p.multi && <button className={"iconbtn" + (p.broadcast ? " on warn" : "")} title="Broadcast typing to all panes" onClick={p.toggleBroadcast}><Radio size={16} /></button>}
        <button className="iconbtn opt" title="Open SFTP" onClick={p.openSftp}><FolderOpen size={16} /></button>
        <button className="iconbtn opt" title="Open Kubernetes" onClick={p.openKube}><Boxes size={16} /></button>
        {p.multi && <button className="iconbtn" title="Close pane" onClick={p.closePane}><X size={16} /></button>}</div>
    </div>
    <div className="xt" ref={box} style={{ display: live ? "block" : "none", background: scheme.background, position: "relative" }}>
      {sug && <div className="ac" style={{ left: Math.min(sug.x, 400), top: sug.y }}>{sug.list.map((c, i) => <div key={c} className={"acrow" + (i === sug.sel ? " sel" : "")} onMouseDown={(e) => { e.preventDefault(); accept(c); s.term.focus(); }}><span className="m">{c.slice(0, s.line.buf.length)}</span>{c.slice(s.line.buf.length)}</div>)}
        <div className="achint">→ / Tab accept · ⌥↑↓ or Ctrl+N/P choose · Esc dismiss</div></div>}
    </div>
  </div>);
}
