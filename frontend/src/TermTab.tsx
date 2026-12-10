import { useEffect, useRef } from "react";
import { TermView } from "./Terminal";
import { SnippetPanel } from "./Snippets";
import { createSession, disposeSession, getSession } from "./sessions";
import { schemeFor } from "./Terminal";
import { getSettings } from "./prefs";
import type { Host } from "./api";

export type Node = { k: "leaf"; id: string } | { k: "split"; dir: "h" | "v"; ratio: number; a: Node; b: Node };
export type TermTabState = { tree: Node; active: string; snip: boolean; bcast: boolean };
export const newPaneId = () => "p-" + crypto.randomUUID();
export const newTermTabState = (pane: string): TermTabState => ({ tree: { k: "leaf", id: pane }, active: pane, snip: false, bcast: false });
export const leaves = (n: Node): string[] => (n.k === "leaf" ? [n.id] : [...leaves(n.a), ...leaves(n.b)]);
export const mergeTrees = (target: Node, dragged: Node, dir: "h" | "v"): Node => ({ k: "split", dir, ratio: 0.5, a: target, b: dragged });

function splitLeaf(n: Node, id: string, dir: "h" | "v", nl: string): Node {
  if (n.k === "leaf") return n.id === id ? { k: "split", dir, ratio: 0.5, a: n, b: { k: "leaf", id: nl } } : n;
  return { ...n, a: splitLeaf(n.a, id, dir, nl), b: splitLeaf(n.b, id, dir, nl) };
}
function removeLeaf(n: Node, id: string): Node | null {
  if (n.k === "leaf") return n.id === id ? null : n;
  const a = removeLeaf(n.a, id), b = removeLeaf(n.b, id);
  if (!a) return b; if (!b) return a;
  return { ...n, a, b };
}
function setRatio(n: Node, path: string, r: number): Node {
  if (n.k === "leaf") return n;
  if (path === "") return { ...n, ratio: r };
  return path[0] === "a" ? { ...n, a: setRatio(n.a, path.slice(1), r) } : { ...n, b: setRatio(n.b, path.slice(1), r) };
}

export function TermTab({ state, setState, hosts, theme, openSftp, openKube, editHost, visible }: { state: TermTabState; setState: (f: (s: TermTabState) => TermTabState) => void; hosts: Host[]; theme: string; openSftp: (h: Host) => void; openKube: (h: Host) => void; editHost: (h: Host) => void; visible: boolean }) {
  const { tree, active, snip, bcast } = state;
  const box = useRef<HTMLDivElement>(null);
  const ids = leaves(tree); const multi = ids.length > 1;

  // broadcast: every pane in this tab receives what is typed in any of them
  useEffect(() => {
    const ss = ids.map((id) => getSession(id)).filter(Boolean);
    ss.forEach((x) => { x!.inputHook = bcast ? (_id, d) => ids.forEach((i) => getSession(i)?.input(d)) : null; });
    return () => ss.forEach((x) => { x!.inputHook = null; });
  }, [bcast, ids.join(",")]);

  const split = (fromId: string, dir: "h" | "v", hostId: string) => {
    const h = hosts.find((x) => x.id === hostId); if (!h) return;
    const s = getSettings(); const id = newPaneId();
    createSession(id, h, schemeFor(s.scheme, theme), s.fontSize);
    setState((t) => ({ ...t, tree: splitLeaf(t.tree, fromId, dir, id), active: id }));
  };
  const close = (id: string) => { disposeSession(id); setState((t) => { const r = removeLeaf(t.tree, id) ?? t.tree; return { ...t, tree: r, active: t.active === id ? leaves(r)[0] : t.active, bcast: leaves(r).length < 2 ? false : t.bcast }; }); };
  const run = (text: string, enter: boolean) => {
    const sess = getSession(active) ?? getSession(ids[0]); if (!sess) return false;
    sess.input(text.replace(/\r?\n/g, "\r") + (enter ? "\r" : "")); sess.term.focus(); return true;
  };

  type Rect = { l: number; t: number; w: number; h: number };
  const rects = new Map<string, Rect>(); const dividers: { key: string; path: string; dir: "h" | "v"; r: Rect; parent: Rect }[] = [];
  const layout = (n: Node, r: Rect, path: string) => {
    if (n.k === "leaf") { rects.set(n.id, r); return; }
    if (n.dir === "h") { const w1 = r.w * n.ratio; layout(n.a, { ...r, w: w1 }, path + "a"); layout(n.b, { ...r, l: r.l + w1, w: r.w - w1 }, path + "b"); dividers.push({ key: path || "root", path, dir: "h", r: { l: r.l + w1, t: r.t, w: 0, h: r.h }, parent: r }); }
    else { const h1 = r.h * n.ratio; layout(n.a, { ...r, h: h1 }, path + "a"); layout(n.b, { ...r, t: r.t + h1, h: r.h - h1 }, path + "b"); dividers.push({ key: path || "root", path, dir: "v", r: { l: r.l, t: r.t + h1, w: r.w, h: 0 }, parent: r }); }
  };
  layout(tree, { l: 0, t: 0, w: 100, h: 100 }, "");
  const pct = (x: number) => x + "%";

  return (<div className="tterm" style={{ display: visible ? "flex" : "none" }}>
    <div className="tpanes" ref={box}>
      {ids.map((id) => { const r = rects.get(id)!; const sess = getSession(id); if (!sess) return null; return <div key={id} className="pane-abs" style={{ left: pct(r.l), top: pct(r.t), width: pct(r.w), height: pct(r.h) }}>
        <TermView session={sess} hosts={hosts} theme={theme} active={active === id} multi={multi} snipOpen={snip} broadcast={bcast}
          onActivate={() => setState((t) => (t.active === id ? t : { ...t, active: id }))} split={(d, hid) => split(id, d, hid)} closePane={() => close(id)}
          toggleSnip={() => setState((t) => ({ ...t, snip: !t.snip }))} toggleBroadcast={() => setState((t) => ({ ...t, bcast: !t.bcast }))}
          openSftp={() => openSftp(sess.host)} openKube={() => openKube(sess.host)} editHost={() => editHost(sess.host)} /></div>; })}
      {dividers.map((d) => <Divider key={d.key} dir={d.dir} style={d.dir === "h" ? { left: `calc(${pct(d.r.l)} - 2px)`, top: pct(d.r.t), height: pct(d.r.h) } : { left: pct(d.r.l), top: `calc(${pct(d.r.t)} - 2px)`, width: pct(d.r.w) }}
        onRatio={(rt) => setState((t) => ({ ...t, tree: setRatio(t.tree, d.path, rt) }))} area={() => box.current!.getBoundingClientRect()} parent={d.parent} />)}
    </div>
    {snip && <SnippetPanel run={run} close={() => setState((t) => ({ ...t, snip: false }))} />}
  </div>);
}

function Divider({ dir, onRatio, style, area, parent }: { dir: "h" | "v"; onRatio: (r: number) => void; style: React.CSSProperties; area: () => DOMRect; parent: { l: number; t: number; w: number; h: number } }) {
  const down = (e: React.MouseEvent) => {
    e.preventDefault();
    const move = (ev: MouseEvent) => {
      const box = area();
      const px = ((ev.clientX - box.left) / box.width) * 100, py = ((ev.clientY - box.top) / box.height) * 100;
      const r = dir === "h" ? (px - parent.l) / parent.w : (py - parent.t) / parent.h;
      onRatio(Math.min(0.85, Math.max(0.15, r)));
    };
    const up = () => { window.removeEventListener("mousemove", move); window.removeEventListener("mouseup", up); document.body.style.cursor = ""; };
    document.body.style.cursor = dir === "h" ? "col-resize" : "row-resize";
    window.addEventListener("mousemove", move); window.addEventListener("mouseup", up);
  };
  return <div className={"divider abs " + dir} style={style} onMouseDown={down} />;
}
