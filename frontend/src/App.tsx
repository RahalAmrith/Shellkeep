import { useCallback, useEffect, useRef, useState } from "react";
import { Server, KeyRound, Network, Code2, FolderOpen, ShieldCheck, History, Search, Plus, X, ChevronsLeft, Sun, Moon, Terminal as TermIcon, Trash2, Pencil, RefreshCw, CheckCircle2, AlertTriangle, Settings as SettingsIcon, MoreHorizontal, Copy, Lock, Columns2, Rows2, SquareTerminal as Terminal2, Folder, ChevronRight, FolderPlus, Download, Boxes } from "lucide-react";
import { api, errMsg, type Host, type AzStatus, type KnownHost, type Group } from "./api";
import { COLORS } from "./consts";
import { pathOf, pathName, descendants, hostsIn, effectiveGroupJump } from "./groupUtil";
import { TermTab, newPaneId, newTermTabState, leaves, mergeTrees, type TermTabState } from "./TermTab";
import { createSession, disposeSession, getSession } from "./sessions";
import { getSettings, setSettings, useSettings } from "./prefs";
import { useUpdate, checkForUpdate, loadVersion, pendingUpdate } from "./update";
import { schemeFor } from "./Terminal";
import { SnippetsPage } from "./Snippets";
import { ForwardsPage } from "./Forwards";
import { SftpView } from "./Sftp";
import { KubeView } from "./Kube";
import { Editor } from "./Editor";
import { Logo } from "./Logo";
import { HistoryPage } from "./History";
import { SettingsPage } from "./Settings";
import { JumpEditor } from "./JumpEditor";
import { Modal } from "./Modal";
import { hostIcon } from "./hostIcons";

type Tab = { id: string; kind: "vault" | "terminal" | "sftp" | "kube"; hostId?: string; term?: TermTabState };
const NAV = [["Hosts", Server, true], ["Accounts", KeyRound, true], ["Known Hosts", ShieldCheck, true], ["Port Forwarding", Network, true], ["Snippets", Code2, true], ["History", History, true], ["Settings", SettingsIcon, true]] as const;
function HostCard({ h, hosts, groups, open, edit, changed }: { h: Host; hosts: Host[]; groups: Group[]; open: (h: Host, k: "terminal" | "sftp" | "kube") => void; edit: (h: Host) => void; changed: () => void }) {
  const I = hostIcon(h.icon); const [menu, setMenu] = useState(false); const [askDel, setAskDel] = useState(false); const [err, setErr] = useState(""); const [copied, setCopied] = useState(false);
  const chain = h.jumpMode === "inherit" ? effectiveGroupJump(groups, h.groupId) : h.jumpMode === "direct" ? [] : h.jump;
  const via = chain.map((id) => hosts.find((x) => x.id === id)?.label ?? "?").join(" → ");
  const hop = (x: Host | undefined) => (x ? `${x.user ? x.user + "@" : ""}${x.addr}${x.port !== 22 ? ":" + x.port : ""}` : "");
  const sshCmd = () => `ssh${chain.length ? " -J " + chain.map((id) => hop(hosts.find((x) => x.id === id))).join(",") : ""}${h.port !== 22 ? " -p " + h.port : ""} ${h.user ? h.user + "@" : ""}${h.addr}`;
  const stop = (e: React.SyntheticEvent) => e.stopPropagation();
  const run = (f: () => void) => (e: React.MouseEvent) => { e.stopPropagation(); setMenu(false); f(); };
  return (<>
    <div className={"card hostcard" + (menu ? " menu-open" : "")} style={{ ["--c" as string]: h.color }} onDoubleClick={() => open(h, "terminal")} onContextMenu={(e) => { e.preventDefault(); setMenu(true); }} tabIndex={0} onKeyDown={(e) => e.key === "Enter" && open(h, "terminal")}>
      <div className="tile"><I size={22} /></div>
      <div className="info"><div className="t" title={h.label}>{h.label}</div><div className="s" title={`ssh ${h.user ? h.user + "@" : ""}${h.addr}:${h.port} · ${via || "direct connection"}`}>ssh · {h.user ? h.user + "@" : ""}{h.addr}{h.port !== 22 ? ":" + h.port : ""} · {via ? "via " + via : "direct"}</div>
        {h.tags.length > 0 && <div className="tagrow" title={h.tags.join(", ")}>{h.tags.slice(0, 4).map((t) => <span key={t} className="tagbadge">#{t}</span>)}{h.tags.length > 4 && <span className="tagbadge more">+{h.tags.length - 4}</span>}</div>}</div>
      <div className="hover" onDoubleClick={stop} onMouseDown={stop}>
        <button className="qbtn" title="Open terminal" onClick={run(() => open(h, "terminal"))}><TermIcon size={15} /></button>
        <button className="qbtn" title="Open SFTP" onClick={run(() => open(h, "sftp"))}><FolderOpen size={15} /></button>
        <button className="qbtn" title="Open Kubernetes" onClick={run(() => open(h, "kube"))}><Boxes size={15} /></button>
        <button className={"qbtn" + (menu ? " on" : "")} title="More actions" onClick={(e) => { e.stopPropagation(); setMenu(!menu); }}><MoreHorizontal size={16} /></button></div>
      <span className="badge">{h.auth}</span>
      {menu && <><div style={{ position: "fixed", inset: 0, zIndex: 29 }} onClick={(e) => { e.stopPropagation(); setMenu(false); }} onContextMenu={(e) => { e.preventDefault(); e.stopPropagation(); setMenu(false); }} />
        <div className="cmenu" onClick={stop} onDoubleClick={stop}>
          <button onClick={run(() => open(h, "terminal"))}><TermIcon size={14} /> Connect (terminal)</button>
          <button onClick={run(() => open(h, "sftp"))}><FolderOpen size={14} /> Open SFTP</button>
          <button onClick={run(() => open(h, "kube"))}><Boxes size={14} /> Open Kubernetes</button>
          <hr /><button onClick={run(() => edit(h))}><Pencil size={14} /> Edit</button>
          <button onClick={run(() => api.duplicate(h.id).then(changed).catch((e2) => setErr(errMsg(e2))))}><Copy size={14} /> Duplicate</button>
          <button onClick={run(() => { navigator.clipboard?.writeText(sshCmd()); setCopied(true); setTimeout(() => setCopied(false), 1500); })}><Terminal2 size={14} /> Copy SSH command</button>
          <hr /><button className="danger" onClick={run(() => setAskDel(true))}><Trash2 size={14} /> Delete…</button></div></>}
      {copied && <div className="flash" style={{ position: "absolute", right: 10, bottom: 8, margin: 0, padding: "3px 9px" }}>SSH command copied</div>}
    </div>
    {askDel && <Modal title={`Delete “${h.label}”?`} danger okLabel="Delete" cancel={() => { setAskDel(false); setErr(""); }} ok={() => api.remove(h.id).then(() => { setAskDel(false); changed(); }).catch((e2) => setErr(errMsg(e2)))}>
      <div style={{ color: "var(--muted)" }}>The saved password and settings for this host will be removed.</div>{err && <div className="errbox">{err}</div>}</Modal>}
    {err && !askDel && <div className="errbox" style={{ gridColumn: "1/-1" }}>{err}</div>}
  </>);
}

function GroupEditor({ g, parentDefault, groups, hosts, done, close }: { g: Group | null; parentDefault?: string; groups: Group[]; hosts: Host[]; done: () => void; close: () => void }) {
  const [name, setName] = useState(g?.name ?? ""); const [color, setColor] = useState(g?.color ?? COLORS[4]); const [jump, setJump] = useState<string[]>(g?.jump ?? []);
  const [parent, setParent] = useState(g ? g.parentId : parentDefault ?? ""); const [mode, setMode] = useState<Group["jumpMode"]>(g?.jumpMode ?? (parentDefault ? "inherit" : "custom"));
  const [err, setErr] = useState(""); const [askDel, setAskDel] = useState(false);
  const blocked = g ? descendants(groups, g.id) : new Set<string>();
  const parents = groups.filter((x) => !blocked.has(x.id)).sort((a, b) => pathName(groups, a.id).localeCompare(pathName(groups, b.id)));
  const eff = parent ? effectiveGroupJump(groups, parent) : [];
  const save = async () => { try { await api.saveGroup({ id: g?.id ?? "", name, color, jump, parentId: parent, jumpMode: parent || mode !== "inherit" ? mode : "direct" }); done(); } catch (e) { setErr(errMsg(e)); } };
  const kids = g ? groups.filter((x) => x.parentId === g.id).length : 0; const members = g ? hosts.filter((h) => h.groupId === g.id).length : 0;
  return (<><Modal title={g ? "Edit group" : "New group"} ok={save} okLabel="Save" cancel={close} wide>
    <div className="field"><label>Name</label><input className="input" autoFocus value={name} onChange={(e) => setName(e.target.value)} placeholder="e.g. UK South" onKeyDown={(e) => e.key === "Enter" && save()} /></div>
    <div className="field"><label>Inside group</label><select className="input" value={parent} onChange={(e) => { setParent(e.target.value); if (!e.target.value && mode === "inherit") setMode("custom"); }}><option value="">None (top level)</option>{parents.map((x) => <option key={x.id} value={x.id}>{pathName(groups, x.id)}</option>)}</select></div>
    <div className="field"><label>Colour</label><div className="swatches">{COLORS.map((c) => <i key={c} className={c === color ? "on" : ""} style={{ background: c }} onClick={() => setColor(c)} />)}</div></div>
    <div className="field"><label>Default jump chain for hosts and subgroups</label>
      <div className="seg" style={{ marginBottom: 10 }}>{(parent ? ["inherit", "direct", "custom"] : ["direct", "custom"]).map((m) => <button key={m} className={mode === m || (!parent && m === "direct" && mode === "inherit") ? "on" : ""} onClick={() => setMode(m as Group["jumpMode"])}>{m === "inherit" ? "Inherit from parent" : m === "direct" ? "Direct" : "Custom"}</button>)}</div>
      {mode === "inherit" && parent && <div className="note">{eff.length ? "Via " + eff.map((id) => hosts.find((h) => h.id === id)?.label ?? "?").join(" → ") + " (from “" + pathName(groups, parent) + "”)" : "The parent has no jump hosts — direct."}</div>}
      {mode === "direct" && <div className="note">Direct connection (stops inheritance from parent groups).</div>}
      {mode === "custom" && <JumpEditor value={jump} onChange={setJump} hosts={hosts} />}</div>
    {g && <button className="btn" onClick={() => setAskDel(true)}><Trash2 size={14} /> Delete group</button>}
    {err && <div className="errbox">{err}</div>}</Modal>
    {askDel && g && <Modal title={`Delete group “${g.name}”?`} danger okLabel="Delete group" cancel={() => setAskDel(false)} ok={() => api.deleteGroup(g.id).then(done).catch((e) => { setAskDel(false); setErr(errMsg(e)); })}><div style={{ color: "var(--muted)" }}>Its {members} host{members === 1 ? "" : "s"} and {kids} subgroup{kids === 1 ? "" : "s"} are kept and move up one level. Anything that inherited this group's jump chain keeps the same route.</div></Modal>}</>);
}

function Vault({ hosts, groups, loaded, changed, open, edit, add, addGroup, editGroup }: { hosts: Host[]; groups: Group[]; loaded: boolean; changed: () => void; open: (h: Host, k: "terminal" | "sftp" | "kube") => void; edit: (h: Host) => void; add: (group?: string) => void; addGroup: (parent?: string) => void; editGroup: (g: Group) => void }) {
  const [q, setQ] = useState(""); const [tag, setTag] = useState("all"); const [grp, setGrp] = useState<string | null>(null);
  const tags = [...new Set(hosts.flatMap((h) => h.tags))];
  const cur = groups.find((g) => g.id === grp) ?? null;
  const crumbs = cur ? pathOf(groups, cur.id) : [];
  const scope = cur ? descendants(groups, cur.id) : null;
  const filtering = !!q || tag !== "all";
  const match = (h: Host) => (h.label + h.addr + h.user + h.tags.join()).toLowerCase().includes(q.toLowerCase()) && (tag === "all" || h.tags.includes(tag));
  // while searching/filtering show a flat result list (within the current group subtree); otherwise show this level only
  // home = every host; inside a group = every host in that group and all of its nested subgroups
  const shown = hosts.filter((h) => match(h) && (!scope || scope.has(h.groupId)));
  const subgroups = filtering ? [] : groups.filter((g) => (cur ? g.parentId === cur.id : !g.parentId || !groups.some((x) => x.id === g.parentId)));
  const jumpText = (g: Group) => { const e = effectiveGroupJump(groups, g.id); return e.length ? " · via " + e.map((id) => hosts.find((h) => h.id === id)?.label ?? "?").join(" → ") : ""; };
  return (<div className="vault">
    <div className="toolbar">
      <div className="search"><Search size={16} /><input placeholder={cur ? `Search in ${cur.name}…` : "Search hosts, tags…"} value={q} onChange={(e) => setQ(e.target.value)} /></div>
      <button className="btn" onClick={() => addGroup(cur?.id)}><FolderPlus size={16} /> NEW GROUP</button>
      <button className="btn primary" onClick={() => add(cur?.id)}><Plus size={16} /> NEW HOST</button>
    </div>
    {tags.length > 0 && <div className="chips">{["all", ...tags].map((t) => <span key={t} className={"chip" + (tag === t ? " on" : "")} onClick={() => setTag(t)} style={{ cursor: "pointer" }}>{t === "all" ? "All hosts" : "#" + t}</span>)}</div>}
    {cur && <div className="crumbs"><button onClick={() => setGrp(null)}>All hosts</button>{crumbs.map((c, i) => <span key={c.id} style={{ display: "inline-flex", alignItems: "center", gap: 6 }}><ChevronRight size={14} />{i < crumbs.length - 1 ? <button onClick={() => setGrp(c.id)}>{c.name}</button> : <b>{c.name}</b>}</span>)}<button className="iconbtn" style={{ marginLeft: 6 }} title="Edit group" onClick={() => editGroup(cur)}><Pencil size={14} /></button></div>}
    {subgroups.length > 0 && <><h3 className="sec">{cur ? "Subgroups" : "Groups"}</h3><div className="grid">{subgroups.map((g) => { const n = hostsIn(groups, hosts, g.id).length; const sub = groups.filter((x) => x.parentId === g.id).length; return <div key={g.id} className="card gcard" style={{ ["--c" as string]: g.color }} onClick={() => setGrp(g.id)} onContextMenu={(e) => { e.preventDefault(); editGroup(g); }}>
      <div className="tile"><Folder size={20} /></div><div className="info"><div className="t" title={g.name}>{g.name}</div><div className="s">{n} host{n === 1 ? "" : "s"}{sub ? ` · ${sub} subgroup${sub === 1 ? "" : "s"}` : ""}{jumpText(g)}</div></div>
      <div className="hover"><span title="Edit group" onClick={(e) => { e.stopPropagation(); editGroup(g); }}>⋯</span></div></div>; })}</div></>}
    {loaded && hosts.length === 0 && groups.length === 0 ? <div className="empty"><b style={{ color: "var(--text)", fontSize: 16 }}>No hosts yet</b><br />Add your first host to connect over SSH or SFTP, or create a group to organise them.<br /><br /><button className="btn primary" onClick={() => add()}><Plus size={16} /> New host</button></div>
      : shown.length > 0 ? <><h3 className="sec">{filtering ? "Results" : cur ? `Hosts in ${cur.name} (including subgroups)` : "All hosts"} · {shown.length}</h3><div className="grid">{shown.map((h) => <HostCard key={h.id} h={h} hosts={hosts} groups={groups} open={open} edit={edit} changed={changed} />)}</div><div style={{ color: "var(--muted)", fontSize: 12 }}>Double-click a host to connect · right-click or ⋯ for more</div></>
      : loaded && (cur && !filtering && subgroups.length === 0 ? <div className="empty">This group is empty.<br /><br /><button className="btn primary" onClick={() => add(cur.id)}><Plus size={16} /> New host in {cur.name}</button></div> : filtering ? <div className="empty">No hosts match.</div> : null)}
  </div>);
}

function Accounts({ az, refresh }: { az: AzStatus | null; refresh: () => void }) {
  const [busy, setBusy] = useState(""); const [err, setErr] = useState("");
  const act = async (k: string, f: () => Promise<void>) => { setBusy(k); setErr(""); try { await f(); } catch (e) { setErr(errMsg(e)); } finally { setBusy(""); refresh(); } };
  return (<div className="vault"><h3 className="sec">Azure CLI (Entra ID)</h3>
    <div className="cc" style={{ width: "auto", maxWidth: 640 }}>
      {az === null ? "Checking…" : <>
        <div style={{ display: "flex", gap: 10, alignItems: "center", fontWeight: 650 }}>{az.found && !az.code ? <CheckCircle2 color="var(--ok)" size={18} /> : <AlertTriangle color="var(--warn)" size={18} />}
          {az.found && !az.code ? "Ready — certificates are requested via your Azure CLI" : az.code === "AZCLI_MISSING" ? "Azure CLI not found" : az.code === "ENTRA_LOGIN_REQUIRED" ? "Not signed in" : az.code === "AZCLI_EXT_MISSING" ? "Azure CLI ssh extension missing" : az.code}</div>
        <div style={{ color: "var(--muted)", margin: "10px 0" }}>{az.found ? `az ${az.version} · ssh extension ${az.sshExt || "—"} · cloud ${az.cloud || "—"}` : "Install the Azure CLI to use Entra-based hosts: macOS `brew install azure-cli`, Windows `winget install -e --id Microsoft.AzureCLI`."}</div>
        {az.detail && az.code && <div className="errbox">{az.detail}</div>}
        <div style={{ display: "flex", gap: 8, marginTop: 12 }}>
          <button className="btn" onClick={refresh}><RefreshCw size={14} /> Re-check</button>
          {az.found && !az.sshExt && <button className="btn primary" disabled={!!busy} onClick={() => act("ext", api.azInstallExt)}>{busy === "ext" ? "Installing…" : "Install ssh extension"}</button>}
          {az.found && !az.loggedIn && <button className="btn primary" disabled={!!busy} onClick={() => act("login", api.azLogin)}>{busy === "login" ? "Waiting for browser sign-in…" : "Sign in with Azure CLI"}</button>}
        </div>
        {err && <div className="errbox" style={{ marginTop: 10 }}>{err}</div>}</>}
    </div>
    <div style={{ color: "var(--muted)", fontSize: 12, marginTop: 14, maxWidth: 640 }}>This app never stores Entra tokens: it asks <code>az ssh cert</code> for a short-lived SSH certificate each time. Use authentication “Azure CLI (Entra)” on a host to enable it.</div></div>);
}

function Known() {
  const [rows, setRows] = useState<KnownHost[]>([]); const load = () => api.known().then(setRows);
  useEffect(() => { load(); }, []);
  return (<div className="vault"><h3 className="sec">Known hosts · {rows.length}</h3>
    {rows.length === 0 ? <div className="empty">No trusted host keys yet. They are added when you accept a fingerprint on first connect.</div> :
      <div className="card" style={{ display: "block", padding: 0 }}>{rows.map((k) => <div className="row" style={{ gridTemplateColumns: "1.2fr 1fr 2fr 40px" }} key={k.hostPort + k.keyType}><span>{k.hostPort}</span><span className="m">{k.keyType}</span><span className="m" style={{ fontFamily: "ui-monospace,Menlo,monospace" }}>{k.fp}</span><button className="iconbtn" title="Forget" onClick={() => api.forget(k.hostPort, k.keyType).then(load)}><Trash2 size={14} /></button></div>)}</div>}</div>);
}

export default function App({ unlockTick, onLock, refreshVault }: { unlockTick: number; onLock: () => void; refreshVault: () => void }) {
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [collapsed, setCollapsed] = useState(false);
  const [hosts, setHosts] = useState<Host[]>([]); const [loaded, setLoaded] = useState(false); const [loadErr, setLoadErr] = useState("");
  const [az, setAz] = useState<AzStatus | null>(null);
  const [tabs, setTabs] = useState<Tab[]>([{ id: "vault", kind: "vault" }]);
  const [active, setActive] = useState("vault"); const [nav, setNav] = useState("Hosts");
  const [editing, setEditing] = useState<Host | null | undefined>(undefined); const [newInGroup, setNewInGroup] = useState<string | undefined>(undefined);
  const [groups, setGroups] = useState<Group[]>([]); const [editGroup, setEditGroup] = useState<Group | null | undefined>(undefined); const [newGroupParent, setNewGroupParent] = useState<string | undefined>(undefined);
  useEffect(() => { document.documentElement.dataset.theme = theme; }, [theme]);
  useEffect(() => { loadVersion(); const t = setTimeout(() => checkForUpdate(), 4000); return () => clearTimeout(t); }, []);
  const upd = pendingUpdate(useUpdate(), useSettings().skippedVersion);
  const reload = useCallback(() => Promise.all([api.hosts(), api.groups()]).then(([h, g]) => { setHosts(h); setGroups(g); setLoaded(true); }).catch((e) => setLoadErr(errMsg(e))), []);
  const refreshAz = useCallback(() => { setAz(null); api.azStatus().then(setAz).catch(() => {}); }, []);
  useEffect(() => { reload(); refreshAz(); }, [unlockTick]);
  const open = (h: Host, kind: "terminal" | "sftp" | "kube") => {
    if (kind === "sftp" || kind === "kube") { const id = kind + h.id; setTabs((t) => (t.some((x) => x.id === id) ? t : [...t, { id, kind, hostId: h.id }])); setActive(id); return; }
    const pane = newPaneId(); const s = getSettings(); createSession(pane, h, schemeFor(s.scheme, theme), s.fontSize);
    const id = "t-" + crypto.randomUUID(); setTabs((t) => [...t, { id, kind: "terminal", hostId: h.id, term: newTermTabState(pane) }]); setActive(id);
  };
  const close = (id: string) => { const tb = tabs.find((x) => x.id === id); if (tb?.term) leaves(tb.term.tree).forEach(disposeSession); setTabs((t) => t.filter((x) => x.id !== id)); if (active === id) setActive("vault"); };
  const setTerm = (id: string) => (f: (s: TermTabState) => TermTabState) => setTabs((t) => t.map((x) => (x.id === id && x.term ? { ...x, term: f(x.term) } : x)));
  const cur = tabs.find((t) => t.id === active) ?? tabs[0];
  const hostOf = (t: Tab) => hosts.find((h) => h.id === t.hostId);
  const paneHosts = (t: Tab) => (t.term ? leaves(t.term.tree).map((id) => getSession(id)?.host).filter(Boolean) as Host[] : []);
  const tabTitle = (t: Tab) => { if (t.kind === "vault") return "Vault"; if (t.kind === "sftp") return "SFTP · " + (hostOf(t)?.label ?? "?"); if (t.kind === "kube") return "Kubernetes · " + (hostOf(t)?.label ?? "?"); const hs = paneHosts(t); return (hs[0]?.label ?? "?") + (hs.length > 1 ? ` +${hs.length - 1}` : ""); };
  const tabColor = (t: Tab) => (t.kind === "terminal" ? paneHosts(t)[0]?.color : hostOf(t)?.color);
  const sessions = tabs.reduce((n, t) => n + (t.term ? leaves(t.term.tree).length : t.kind === "sftp" || t.kind === "kube" ? 1 : 0), 0);

  // ---- drag a terminal tab onto another terminal tab to merge it as a split ----
  const [drag, setDrag] = useState<null | { id: string; x: number; y: number; over: string | null }>(null);
  const [mergeAsk, setMergeAsk] = useState<null | { from: string; to: string; x: number; y: number }>(null);
  const tabDown = (e: React.MouseEvent, t: Tab) => {
    if (e.button !== 0 || t.kind !== "terminal") return;
    const sx = e.clientX, sy = e.clientY; let started = false;
    const overOf = (x: number, y: number) => { const el = document.elementFromPoint(x, y)?.closest("[data-tabid]") as HTMLElement | null; const id = el?.dataset.tabid ?? null; return id && id !== t.id && tabsRef.current.find((q) => q.id === id)?.kind === "terminal" ? id : null; };
    const move = (ev: MouseEvent) => { if (!started && Math.hypot(ev.clientX - sx, ev.clientY - sy) < 6) return; started = true; setDrag({ id: t.id, x: ev.clientX, y: ev.clientY, over: overOf(ev.clientX, ev.clientY) }); };
    const up = (ev: MouseEvent) => {
      window.removeEventListener("mousemove", move); window.removeEventListener("mouseup", up);
      if (!started) return; setDrag(null);
      const to = overOf(ev.clientX, ev.clientY); if (to) { suppressClick.current = true; setTimeout(() => (suppressClick.current = false), 50); setMergeAsk({ from: t.id, to, x: ev.clientX, y: ev.clientY }); }
    };
    window.addEventListener("mousemove", move); window.addEventListener("mouseup", up);
  };
  const tabsRef = useRef(tabs); tabsRef.current = tabs; const suppressClick = useRef(false);
  const merge = (dir: "h" | "v") => {
    const m = mergeAsk!; setMergeAsk(null);
    setTabs((ts) => { const from = ts.find((x) => x.id === m.from), to = ts.find((x) => x.id === m.to); if (!from?.term || !to?.term) return ts;
      return ts.filter((x) => x.id !== m.from).map((x) => (x.id === m.to ? { ...x, term: { ...to.term!, tree: mergeTrees(to.term!.tree, from.term!.tree, dir), active: from.term!.active, bcast: false } } : x)); });
    setActive(m.to);
  };

  // ---- right-click a terminal tab to duplicate it: a fresh session to the same host ----
  const [tabMenu, setTabMenu] = useState<null | { id: string; x: number; y: number }>(null);
  const duplicateTab = (id: string) => {
    const t = tabs.find((x) => x.id === id); if (!t?.term) return;
    const h = getSession(t.term.active)?.host; if (h) open(h, "terminal");
  };
  return (<div className="app">
    <nav className={"sidebar" + (collapsed ? " collapsed" : "")}>
      <div className="brand"><Logo size={28} />{!collapsed && "Shellkeep"}</div>
      <div className="nav">{NAV.map(([n, I, on]) => <button key={n} className={nav === n && cur.kind === "vault" ? "active" : ""} style={on ? {} : { opacity: 0.45 }} title={on ? "" : "Not implemented yet"} onClick={() => { setNav(n); setActive("vault"); }}><I size={17} />{!collapsed && n}</button>)}</div>
      <div className="spacer" />
      <div className="nav"><button onClick={() => setTheme(theme === "dark" ? "light" : "dark")}>{theme === "dark" ? <Sun size={17} /> : <Moon size={17} />}{!collapsed && (theme === "dark" ? "Light theme" : "Dark theme")}</button>
        <button onClick={onLock} title="Lock vault (⌘L)"><Lock size={17} />{!collapsed && "Lock"}</button>
        <button onClick={() => setCollapsed(!collapsed)}><ChevronsLeft size={17} style={{ transform: collapsed ? "rotate(180deg)" : "" }} />{!collapsed && "Collapse"}</button></div>
    </nav>
    <div className="main">
      <div className="tabbar">
        {tabs.map((t) => <div key={t.id} data-tabid={t.id} className={"tab" + (t.id === active ? " active" : "") + (drag?.over === t.id ? " droptab" : "") + (drag?.id === t.id ? " dragging" : "")} style={{ ["--c" as string]: tabColor(t) }} onMouseDown={(e) => tabDown(e, t)} onClick={() => !suppressClick.current && setActive(t.id)} onContextMenu={(e) => { if (t.kind !== "terminal") return; e.preventDefault(); setTabMenu({ id: t.id, x: e.clientX, y: e.clientY }); }}>
          {t.kind === "vault" ? <Server size={14} /> : t.kind === "kube" ? <Boxes size={14} /> : <span className="dot" style={{ background: tabColor(t) }} />}
          <span style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{tabTitle(t)}</span>
          {t.kind !== "vault" && <span className="x" onMouseDown={(e) => e.stopPropagation()} onClick={(e) => { e.stopPropagation(); close(t.id); }}><X size={12} /></span>}</div>)}
        <button className="iconbtn" title="New host" onClick={() => { setNewInGroup(undefined); setEditing(null); }}><Plus size={16} /></button>
      </div>
      {upd && <div className="updbar"><Download size={14} /><span>Shellkeep <b>{upd.latest}</b> is available <span style={{ opacity: .7 }}>(you have {upd.current})</span></span>
        <button className="btn primary" onClick={() => api.openRelease(upd.url).catch(() => {})}>View release</button>
        <button className="btn" onClick={() => setSettings({ skippedVersion: upd.latest })}>Skip this version</button></div>}
      <div className="content">
        {loadErr && <div className="errbox" style={{ margin: 20 }}>Backend error: {loadErr}</div>}
        {/* keep session tabs mounted so connections survive tab switches */}
        {tabs.filter((t) => t.kind !== "vault").map((t) => { const h = hostOf(t); return <div key={t.id} style={{ display: t.id === active ? "block" : "none", height: "100%" }}>
          {t.kind === "terminal" && t.term ? <TermTab state={t.term} setState={setTerm(t.id)} hosts={hosts} theme={theme} visible={t.id === active} openSftp={(x) => open(x, "sftp")} openKube={(x) => open(x, "kube")} editHost={(x) => setEditing(x)} />
            : t.kind === "kube" && h ? <KubeView host={h} editHost={() => setEditing(h)} visible={t.id === active} />
            : h ? <SftpView host={h} editHost={() => setEditing(h)} /> : null}</div>; })}
        {/* keep mounted across tab switches so e.g. the Vault's current group/search survives switching to a terminal tab and back */}
        <div style={{ display: cur.kind === "vault" ? "block" : "none", height: "100%" }}>
          {nav === "Hosts" ? <Vault hosts={hosts} groups={groups} loaded={loaded} changed={reload} open={open} edit={setEditing} add={(g) => { setNewInGroup(g); setEditing(null); }} addGroup={(p) => { setNewGroupParent(p); setEditGroup(null); }} editGroup={setEditGroup} />
            : nav === "History" ? <HistoryPage hosts={hosts} open={open} /> : nav === "Settings" ? <SettingsPage theme={theme} onLock={onLock} refreshVault={refreshVault} /> : nav === "Accounts" ? <Accounts az={az} refresh={refreshAz} /> : nav === "Known Hosts" ? <Known /> : nav === "Snippets" ? <SnippetsPage /> : nav === "Port Forwarding" ? <ForwardsPage hosts={hosts} />
            : <div className="center"><div className="empty"><b style={{ color: "var(--text)", fontSize: 15 }}>{nav}</b><br />Not implemented yet.</div></div>}
        </div>
        {editGroup !== undefined && <GroupEditor g={editGroup} parentDefault={newGroupParent} groups={groups} hosts={hosts} done={() => { setEditGroup(undefined); reload(); }} close={() => setEditGroup(undefined)} />}
        {editing !== undefined && <Editor key={editing?.id ?? "new"} host={editing} hosts={hosts} groups={groups} defaultGroup={newInGroup} az={az} done={() => { setEditing(undefined); reload(); }} close={() => setEditing(undefined)} />}
      </div>
    </div>
    {drag && <div className="ghost" style={{ left: drag.x + 12, top: drag.y + 12 }}>{tabTitle(tabs.find((x) => x.id === drag.id)!)}{drag.over ? " → merge into split" : ""}</div>}
    {mergeAsk && <><div style={{ position: "fixed", inset: 0, zIndex: 60 }} onClick={() => setMergeAsk(null)} /><div className="cmenu" style={{ position: "fixed", left: Math.min(mergeAsk.x, window.innerWidth - 220), top: mergeAsk.y + 8, zIndex: 61 }}>
      <div style={{ padding: "4px 10px 6px", color: "var(--muted)", fontSize: 11.5 }}>Merge “{tabTitle(tabs.find((x) => x.id === mergeAsk.from)!)}” into “{tabTitle(tabs.find((x) => x.id === mergeAsk.to)!)}”</div>
      <button onClick={() => merge("h")}><Columns2 size={14} /> Split right</button><button onClick={() => merge("v")}><Rows2 size={14} /> Split below</button></div></>}
    {tabMenu && <><div style={{ position: "fixed", inset: 0, zIndex: 60 }} onClick={() => setTabMenu(null)} /><div className="cmenu" style={{ position: "fixed", left: Math.min(tabMenu.x, window.innerWidth - 200), top: tabMenu.y + 4, zIndex: 61 }}>
      <button onClick={() => { duplicateTab(tabMenu.id); setTabMenu(null); }}><Copy size={14} /> Duplicate tab</button></div></>}
    <div className="statusbar"><span><span className="sdot" style={az?.found && !az.code ? {} : { background: "var(--muted)" }} />Azure CLI: {az === null ? "checking…" : az.found && !az.code ? "ready" : az.code || "unavailable"}</span><span>{hosts.length} hosts</span><span>{sessions} open session{sessions === 1 ? "" : "s"}</span></div>
  </div>);
}
