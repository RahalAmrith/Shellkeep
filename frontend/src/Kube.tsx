import { useEffect, useRef, useState } from "react";
import { Terminal as XTerm } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { WebglAddon } from "@xterm/addon-webgl";
import { Boxes, Layers, Network, ServerCog, Activity, RefreshCw, Info, ScrollText, TerminalSquare, X, AlertTriangle, Loader2, Cloud, ArrowLeft, Play, SquareTerminal } from "lucide-react";
import { KubeConn, KubeExecConn, KubeAzureExecConn, errMsg, type Host, type Hop, type Prompt, type KubePod, type KubeResource, type AKSCluster } from "./api";
import { ConnectCard } from "./Terminal";
import { schemeFor } from "./Terminal";
import { getSettings } from "./prefs";
import { fmtAge } from "./consts";

const REFRESH_MS = 5000;
// Resources whose rows can be opened in a describe drawer — events have no single stable
// "describe" target the way a pod/deployment/service/node does, so they're excluded.
const DESCRIBABLE = new Set<KubeResource>(["pods", "deployments", "services", "nodes"]);
const RESOURCES: { id: KubeResource; label: string; icon: React.ReactNode }[] = [
  { id: "pods", label: "Pods", icon: <Boxes size={14} /> },
  { id: "deployments", label: "Deployments", icon: <Layers size={14} /> },
  { id: "services", label: "Services", icon: <Network size={14} /> },
  { id: "nodes", label: "Nodes", icon: <ServerCog size={14} /> },
  { id: "events", label: "Events", icon: <Activity size={14} /> },
];

function StatusDot({ s }: { s: string }) {
  const ok = s === "Running" || s === "Ready" || s === "Completed";
  const warn = s === "Pending" || s === "ContainerCreating" || s === "Terminating" || s === "PodInitializing";
  const color = ok ? "var(--ok)" : warn ? "var(--warn)" : "var(--err)";
  return (<span style={{ display: "inline-flex", alignItems: "center", gap: 6 }}><span style={{ width: 7, height: 7, borderRadius: 99, background: color, flex: "none" }} />{s}</span>);
}

type AzureConnInfo = { resourceGroup: string; cluster: string; subscription: string };

// ---- embedded shell into a pod (bash/sh), self-contained: no session registry, one-shot ----
// `azure` set => tier 2 (local Azure CLI + client-go, no kubectl on the remote host needed);
// otherwise tier 1 (kubectl exec run on the remote host over the existing SSH connection).
function PodShell({ host, context, namespace, pod, container, shell, azure, close }: { host: Host; context: string; namespace: string; pod: string; container: string; shell: "bash" | "sh"; azure?: AzureConnInfo | null; close: () => void }) {
  const box = useRef<HTMLDivElement>(null);
  const [phase, setPhase] = useState<"connecting" | "ready" | "error" | "closed">("connecting");
  const [err, setErr] = useState("");
  useEffect(() => {
    const scheme = schemeFor(getSettings().scheme, "dark");
    const term = new XTerm({ fontFamily: '"JetBrains Mono", Menlo, Consolas, monospace', fontSize: getSettings().fontSize, cursorBlink: true, scrollback: 5000, theme: scheme });
    const fit = new FitAddon(); term.loadAddon(fit);
    term.open(box.current!);
    try { const gl = new WebglAddon(); gl.onContextLoss(() => gl.dispose()); term.loadAddon(gl); } catch { /* DOM renderer fallback */ }
    fit.fit();
    let pend = 0;
    const handlers = {
      data: (d: Uint8Array) => { const n = d.length; term.write(d, () => { pend += n; if (pend >= 32768) { c.ack(pend); pend = 0; } }); },
      status: (s: { t: string; msg?: string }) => {
        if (s.t === "ready") { setPhase("ready"); setTimeout(() => { fit.fit(); c.resize(term.cols, term.rows); term.focus(); }, 0); }
        else if (s.t === "error") { setPhase("error"); setErr(s.msg ?? "exec failed"); }
        else if (s.t === "closed") setPhase("closed");
      },
      close: () => {},
    };
    const c = azure
      ? new KubeAzureExecConn({ hostId: host.id, resourceGroup: azure.resourceGroup, cluster: azure.cluster, subscription: azure.subscription, namespace, pod, container, shell, cols: term.cols, rows: term.rows }, handlers)
      : new KubeExecConn({ hostId: host.id, context, namespace, pod, container, shell, cols: term.cols, rows: term.rows }, handlers);
    term.onData((x) => c.input(x));
    const ro = new ResizeObserver(() => { try { fit.fit(); c.resize(term.cols, term.rows); } catch { /* hidden */ } });
    ro.observe(box.current!);
    return () => { ro.disconnect(); c.close(); term.dispose(); };
  }, [host.id, context, namespace, pod, container, shell, azure?.resourceGroup, azure?.cluster, azure?.subscription]);

  return (<div className="kshell">
    <div className="ptool"><TerminalSquare size={15} /><b>{pod}</b><span style={{ color: "var(--muted)" }}>{container ? container + " · " : ""}{shell}</span>
      <div style={{ marginLeft: "auto" }} />
      {phase === "closed" && <span style={{ color: "var(--err)" }}>session ended</span>}
      <button className="iconbtn" title="Close" onClick={close}><X size={15} /></button></div>
    <div className="xt" style={{ flex: 1, position: "relative" }}>
      {phase === "connecting" && <div className="center" style={{ position: "absolute", inset: 0 }}><Loader2 size={20} className="spin" /></div>}
      {phase === "error" && <div className="errbox" style={{ margin: 14 }}>{err}</div>}
      <div ref={box} style={{ position: "absolute", inset: 0, padding: "4px 8px", display: phase === "ready" || phase === "closed" ? "block" : "none" }} />
    </div>
  </div>);
}

function PodDrawer({ host, conn, context, namespace, pod, azure, close }: { host: Host; conn: KubeConn; context: string; namespace: string; pod: KubePod; azure?: AzureConnInfo | null; close: () => void }) {
  const [tab, setTab] = useState<"describe" | "logs">("describe");
  const [text, setText] = useState(""); const [loading, setLoading] = useState(false); const [err, setErr] = useState("");
  const [container, setContainer] = useState(pod.containers[0] ?? "");
  const [shell, setShell] = useState<null | "bash" | "sh">(null);

  const load = async (which: "describe" | "logs") => {
    setLoading(true); setErr("");
    try {
      const r = which === "describe" ? await conn.describe("pods", pod.name, namespace, context) : await conn.logs(pod.name, namespace, container, context);
      setText(r.text);
    } catch (e) { setErr(errMsg(e)); } finally { setLoading(false); }
  };
  useEffect(() => { load(tab); }, [tab, container]);

  if (shell) return (<div className="kdrawer"><PodShell host={host} context={context} namespace={namespace} pod={pod.name} container={container} shell={shell} azure={azure} close={() => setShell(null)} /></div>);
  return (<div className="kdrawer">
    <div className="ptool">
      <b style={{ minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }} title={pod.name}>{pod.name}</b>
      <span style={{ color: "var(--muted)", flex: "none" }}><StatusDot s={pod.status} /></span>
      <button className="iconbtn" style={{ marginLeft: "auto" }} title="Close" onClick={close}><X size={15} /></button>
    </div>
    <div className="pact" style={{ flexWrap: "wrap" }}>
      {pod.containers.length > 1 && <select className="input" style={{ height: 28, width: 140 }} value={container} onChange={(e) => setContainer(e.target.value)}>{pod.containers.map((c) => <option key={c} value={c}>{c}</option>)}</select>}
      <button className={"btn sm" + (tab === "describe" ? " primary" : "")} onClick={() => setTab("describe")}><Info size={13} /> Describe</button>
      <button className={"btn sm" + (tab === "logs" ? " primary" : "")} onClick={() => setTab("logs")}><ScrollText size={13} /> Logs</button>
      <button className="btn sm" title="Refresh" onClick={() => load(tab)}><RefreshCw size={13} className={loading ? "spin" : ""} /></button>
      <span style={{ flex: 1 }} />
      <button className="btn sm" onClick={() => setShell("bash")}><TerminalSquare size={13} /> Bash</button>
      <button className="btn sm" onClick={() => setShell("sh")}><TerminalSquare size={13} /> sh</button>
    </div>
    <div className="kdtext">{err ? <div className="errbox">{err}</div> : loading && !text ? <div className="center" style={{ padding: 30 }}><Loader2 size={20} className="spin" /></div> : <pre>{text || "(empty)"}</pre>}</div>
  </div>);
}

// ---- read-only describe drawer for resources that don't carry logs/shell (deployments, services, nodes) ----
function DescribeDrawer({ conn, context, resource, namespace, name, close }: { conn: KubeConn; context: string; resource: KubeResource; namespace: string; name: string; close: () => void }) {
  const [text, setText] = useState(""); const [loading, setLoading] = useState(false); const [err, setErr] = useState("");
  const load = async () => {
    setLoading(true); setErr("");
    try { const r = await conn.describe(resource, name, namespace, context); setText(r.text); }
    catch (e) { setErr(errMsg(e)); } finally { setLoading(false); }
  };
  useEffect(() => { load(); }, [resource, namespace, name]);
  return (<div className="kdrawer">
    <div className="ptool">
      <b style={{ minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }} title={name}>{name}</b>
      {namespace && <span style={{ color: "var(--muted)", fontSize: 12 }}>{namespace}</span>}
      <button className="iconbtn" style={{ marginLeft: "auto" }} title="Close" onClick={close}><X size={15} /></button>
    </div>
    <div className="pact">
      <button className="btn sm primary"><Info size={13} /> Describe</button>
      <button className="btn sm" title="Refresh" onClick={load}><RefreshCw size={13} className={loading ? "spin" : ""} /></button>
    </div>
    <div className="kdtext">{err ? <div className="errbox">{err}</div> : loading && !text ? <div className="center" style={{ padding: 30 }}><Loader2 size={20} className="spin" /></div> : <pre>{text || "(empty)"}</pre>}</div>
  </div>);
}

// ---- picking an AKS cluster to drive from the local Azure CLI (tier 2) ----
function AzureClusterPicker({ conn, onConnected, onCancel }: { conn: KubeConn; onConnected: () => void; onCancel: () => void }) {
  const [clusters, setClusters] = useState<AKSCluster[] | null>(null);
  const [listErr, setListErr] = useState("");
  const [q, setQ] = useState("");
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [connectErr, setConnectErr] = useState("");

  useEffect(() => { conn.azureClusters().then((r) => setClusters(r.clusters)).catch((e) => setListErr(errMsg(e))); }, [conn]);

  const keyOf = (c: AKSCluster) => c.subscriptionId + "/" + c.resourceGroup + "/" + c.name;
  const filtered = (clusters ?? []).filter((c) => !q || (c.name + " " + c.resourceGroup + " " + c.subscriptionName).toLowerCase().includes(q.toLowerCase()));

  const connect = async (c: AKSCluster) => {
    setBusyKey(keyOf(c)); setConnectErr("");
    try { await conn.azureConnect(c.resourceGroup, c.name, c.subscriptionId); onConnected(); }
    catch (e) { setConnectErr(errMsg(e)); }
    finally { setBusyKey(null); }
  };

  return (<div style={{ textAlign: "left", width: "100%", maxWidth: 520, marginTop: 14 }}>
    <button className="btn sm" onClick={onCancel} style={{ marginBottom: 10 }}><ArrowLeft size={13} /> Back</button>
    {listErr && <div className="errbox">{listErr}</div>}
    {!listErr && clusters === null && <div className="center" style={{ padding: 20 }}><Loader2 size={18} className="spin" /></div>}
    {clusters !== null && (<>
      <input className="input" placeholder="Search clusters, resource groups, subscriptions…" value={q} onChange={(e) => setQ(e.target.value)} style={{ width: "100%", marginBottom: 8, height: 32 }} />
      {connectErr && <div className="errbox" style={{ marginBottom: 8 }}>{connectErr}</div>}
      <div className="akslist">
        {filtered.length === 0 && <div className="empty">No AKS clusters found in any subscription the signed-in Azure CLI account can see.</div>}
        {filtered.map((c) => {
          const key = keyOf(c);
          return (
            <button key={key} className="aksrow" disabled={busyKey !== null} onClick={() => connect(c)}>
              <Boxes size={14} style={{ flex: "none", color: "var(--muted)" }} />
              <span style={{ minWidth: 0, overflow: "hidden" }}>
                <div style={{ fontWeight: 600, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{c.name}</div>
                <div style={{ color: "var(--muted)", fontSize: 11.5, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{c.resourceGroup} · {c.subscriptionName}</div>
              </span>
              {busyKey === key && <Loader2 size={14} className="spin" style={{ marginLeft: "auto", flex: "none" }} />}
            </button>
          );
        })}
      </div>
    </>)}
  </div>);
}

// ---- ad-hoc "run a kubectl command" box; works the same for both tiers (the backend decides
// whether to run it over SSH or via the local kubectl binary) ----
function KubectlRunner({ conn, context, close }: { conn: KubeConn; context: string; close: () => void }) {
  const [cmd, setCmd] = useState("get pods");
  const [out, setOut] = useState("");
  const [err, setErr] = useState("");
  const [loading, setLoading] = useState(false);
  const [history, setHistory] = useState<string[]>([]);
  const [histIdx, setHistIdx] = useState(-1);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => { inputRef.current?.focus(); }, []);

  const run = async () => {
    const c = cmd.trim();
    if (!c || loading) return;
    setLoading(true); setErr("");
    try { const r = await conn.run(c, context); setOut(r.text); }
    catch (e) { setErr(errMsg(e)); setOut(""); }
    finally {
      setLoading(false);
      setHistory((h) => [c, ...h.filter((x) => x !== c)].slice(0, 50));
      setHistIdx(-1);
    }
  };

  return (<div className="kcmdbar">
    <div className="kcmdrow">
      <span className="kcmdprompt">kubectl</span>
      <input ref={inputRef} className="input kcmdinput" value={cmd} onChange={(e) => setCmd(e.target.value)}
        placeholder="get pods -A"
        onKeyDown={(e) => {
          if (e.key === "Enter") run();
          else if (e.key === "ArrowUp") {
            if (history.length === 0) return;
            const i = Math.min(histIdx + 1, history.length - 1);
            setHistIdx(i); setCmd(history[i]); e.preventDefault();
          } else if (e.key === "ArrowDown") {
            const i = histIdx - 1;
            setHistIdx(i); setCmd(i >= 0 ? history[i] : ""); e.preventDefault();
          }
        }} />
      <button className="btn sm primary" onClick={run} disabled={loading}>{loading ? <Loader2 size={13} className="spin" /> : <Play size={13} />} Run</button>
      <button className="iconbtn" title="Close" onClick={close}><X size={15} /></button>
    </div>
    <div className="kcmdout">{err ? <div className="errbox">{err}</div> : <pre>{out || "(no output yet)"}</pre>}</div>
  </div>);
}

function fmtVal(resource: KubeResource, r: any, col: string): React.ReactNode {
  if (col === "status") return <StatusDot s={r.status} />;
  if (col === "age") return fmtAge(r.createdAt);
  if (col === "lastSeen") return fmtAge(r.lastSeen) + " ago";
  return r[col] ?? "";
}

const COLUMNS: Record<KubeResource, { key: string; label: string }[]> = {
  pods: [{ key: "name", label: "Name" }, { key: "ready", label: "Ready" }, { key: "status", label: "Status" }, { key: "restarts", label: "Restarts" }, { key: "node", label: "Node" }, { key: "age", label: "Age" }],
  deployments: [{ key: "name", label: "Name" }, { key: "ready", label: "Ready" }, { key: "upToDate", label: "Up-to-date" }, { key: "available", label: "Available" }, { key: "age", label: "Age" }],
  services: [{ key: "name", label: "Name" }, { key: "type", label: "Type" }, { key: "clusterIP", label: "Cluster-IP" }, { key: "externalIP", label: "External-IP" }, { key: "ports", label: "Ports" }, { key: "age", label: "Age" }],
  nodes: [{ key: "name", label: "Name" }, { key: "status", label: "Status" }, { key: "roles", label: "Roles" }, { key: "version", label: "Version" }, { key: "cpu", label: "CPU" }, { key: "memory", label: "Memory" }, { key: "age", label: "Age" }],
  events: [{ key: "lastSeen", label: "Last seen" }, { key: "type", label: "Type" }, { key: "reason", label: "Reason" }, { key: "object", label: "Object" }, { key: "message", label: "Message" }],
};

// Starting column widths (px), one per entry in COLUMNS[resource] — user-adjustable by dragging
// the column edges; saved per-resource so the layout sticks between sessions.
const DEFAULT_WIDTHS: Record<KubeResource, number[]> = {
  pods: [260, 80, 110, 90, 160, 90],
  deployments: [280, 90, 120, 120, 90],
  services: [220, 100, 140, 140, 160, 90],
  nodes: [200, 100, 120, 100, 80, 90, 90],
  events: [100, 80, 160, 220, 400],
};

const widthsKey = (r: KubeResource) => "shellkeep.kube.colw." + r;
function loadWidths(r: KubeResource): number[] {
  const def = DEFAULT_WIDTHS[r];
  try {
    const arr = JSON.parse(localStorage.getItem(widthsKey(r)) || "null");
    if (Array.isArray(arr) && arr.length === def.length && arr.every((n) => typeof n === "number" && n >= 50)) return arr;
  } catch { /* ignore */ }
  return [...def];
}
function saveWidths(r: KubeResource, w: number[]) {
  try { localStorage.setItem(widthsKey(r), JSON.stringify(w)); } catch { /* ignore */ }
}

export function KubeView({ host, editHost, visible }: { host: Host; editHost: () => void; visible: boolean }) {
  const conn = useRef<KubeConn | null>(null);
  const [phase, setPhase] = useState<"connecting" | "ready" | "error">("connecting");
  const [hops, setHops] = useState<Hop[]>([]); const [prompt, setPrompt] = useState<Prompt | null>(null); const [err, setErr] = useState(""); const [attempt, setAttempt] = useState(0);
  const [unavail, setUnavail] = useState<{ reason: string; detail: string } | null>(null);
  const [azurePicker, setAzurePicker] = useState(false);
  const [azureInfo, setAzureInfo] = useState<AzureConnInfo | null>(null);
  const [namespaces, setNamespaces] = useState<string[]>([]);
  const [namespace, setNamespace] = useState("");
  const [contexts, setContexts] = useState<string[]>([]);
  const [context, setContext] = useState("");
  const [resource, setResource] = useState<KubeResource>("pods");
  const [rows, setRows] = useState<any[]>([]);
  const [loading, setLoading] = useState(false);
  const [listErr, setListErr] = useState("");
  const [selected, setSelected] = useState<{ resource: KubeResource; row: any } | null>(null);
  const [showRunner, setShowRunner] = useState(false);
  const [widths, setWidths] = useState<number[]>(() => loadWidths(resource));
  useEffect(() => { setWidths(loadWidths(resource)); }, [resource]);
  const dragRef = useRef<{ i: number; startX: number; startW: number } | null>(null);
  const startResize = (i: number) => (e: React.MouseEvent) => {
    e.preventDefault(); e.stopPropagation();
    dragRef.current = { i, startX: e.clientX, startW: widths[i] };
    const onMove = (ev: MouseEvent) => {
      const d = dragRef.current; if (!d) return;
      setWidths((old) => { const n = [...old]; n[d.i] = Math.max(50, d.startW + (ev.clientX - d.startX)); return n; });
    };
    const onUp = () => {
      dragRef.current = null;
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
      setWidths((w) => { saveWidths(resource, w); return w; });
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  };

  useEffect(() => {
    setPhase("connecting"); setHops([]); setErr(""); setPrompt(null); setUnavail(null); setAzurePicker(false); setAzureInfo(null); setRows([]); setSelected(null);
    const c = new KubeConn(host.id, "", {
      status: (s) => {
        if (s.t === "hop") setHops((h) => { const x = [...h]; x[s.hop.hop] = s.hop; return x; });
        else if (s.t === "prompt") setPrompt(s.prompt);
        else if (s.t === "ready") {
          setPhase("ready"); setPrompt(null); setUnavail(null); setAzurePicker(false);
          setNamespaces(s.namespaces); setContext(s.currentContext);
          if (s.source === "azure" && s.resourceGroup && s.cluster && s.subscription) setAzureInfo({ resourceGroup: s.resourceGroup, cluster: s.cluster, subscription: s.subscription });
          else { setAzureInfo(null); c.contexts().then((r) => setContexts(r.contexts)).catch(() => {}); }
        }
        else if (s.t === "unavailable") { setPhase("ready"); setPrompt(null); setUnavail({ reason: s.reason, detail: s.detail }); }
        else if (s.t === "error") { setErr(s.msg); setPhase("error"); setPrompt(null); }
      },
    });
    conn.current = c;
    return () => { c.close(); };
  }, [host.id, attempt]);

  // Rows from the previous resource/namespace/context don't match the new one's columns — drop
  // them immediately instead of showing stale, mismatched rows while the new list loads. Visibility
  // toggling alone (switching tabs away and back) is excluded on purpose, so that doesn't flicker.
  useEffect(() => { setRows([]); setListErr(""); }, [resource, namespace, context]);

  // load the active resource tab, then poll every 5s — only while this pane is the visible tab
  const loadRef = useRef<() => void>(() => {});
  useEffect(() => {
    if (phase !== "ready" || unavail || !conn.current || !visible) return;
    let alive = true;
    const load = async () => {
      setLoading(true);
      try {
        const r = await conn.current!.list<any>(resource, namespace, context);
        if (alive) { setRows(r.items ?? []); setListErr(""); }
      } catch (e) { if (alive) setListErr(errMsg(e)); } finally { if (alive) setLoading(false); }
    };
    loadRef.current = load;
    load();
    const id = setInterval(load, REFRESH_MS);
    return () => { alive = false; clearInterval(id); };
  }, [phase, unavail, resource, namespace, context, visible]);

  const reply = (a: boolean, v: string) => { if (prompt) conn.current?.reply({ id: prompt.id, accept: a, value: v }); setPrompt(null); };
  if (phase !== "ready") return <ConnectCard title={host.label + " (Kubernetes)"} hops={hops} prompt={prompt} reply={reply} error={phase === "error" ? err : ""} retry={() => setAttempt((a) => a + 1)} edit={editHost} />;

  if (unavail) return (<div className="kube"><div className="kbanner">
    <AlertTriangle size={22} color="var(--warn)" />
    <div style={{ fontWeight: 650, marginTop: 8 }}>Kubernetes isn't available on {host.label}</div>
    <div style={{ color: "var(--muted)", marginTop: 4 }}>{unavail.reason}</div>
    {unavail.detail && <div className="errbox" style={{ marginTop: 10, textAlign: "left", maxWidth: 520 }}>{unavail.detail}</div>}
    {!azurePicker && (<>
      <div style={{ color: "var(--muted)", fontSize: 12, marginTop: 10, maxWidth: 480 }}>That only checked for a working <code>kubectl</code> on the host itself, over the existing SSH connection. You can instead fetch cluster credentials through your local Azure CLI and connect to the cluster directly.</div>
      <div style={{ display: "flex", gap: 8, marginTop: 14 }}>
        <button className="btn primary" onClick={() => setAttempt((a) => a + 1)}><RefreshCw size={14} /> Retry</button>
        <button className="btn" onClick={() => setAzurePicker(true)}><Cloud size={14} /> Connect via Azure CLI</button>
      </div>
    </>)}
    {azurePicker && conn.current && <AzureClusterPicker conn={conn.current} onCancel={() => setAzurePicker(false)} onConnected={() => setAzurePicker(false)} />}
  </div></div>);

  const cols = COLUMNS[resource];
  const gridCols = widths.map((w) => w + "px").join(" ");
  const gridMinWidth = widths.reduce((a, b) => a + b, 0) + (widths.length - 1) * 8 + 28;
  return (<div className="kube">
    <div className="ptool">
      <select className="input" style={{ height: 30, width: 190 }} value={namespace} onChange={(e) => setNamespace(e.target.value)}>
        <option value="">All namespaces</option>
        {namespaces.map((n) => <option key={n} value={n}>{n}</option>)}
      </select>
      {azureInfo
        ? <span style={{ display: "inline-flex", alignItems: "center", gap: 6, height: 30, padding: "0 10px", borderRadius: 8, background: "var(--surface2)", color: "var(--text)", fontSize: 12.5 }}><Cloud size={13} color="var(--accent)" /> {context}</span>
        : <select className="input" style={{ height: 30, width: 190 }} value={context} onChange={(e) => setContext(e.target.value)}>
            {!contexts.includes(context) && context && <option value={context}>{context}</option>}
            {contexts.map((cx) => <option key={cx} value={cx}>{cx}</option>)}
          </select>}
      <div style={{ marginLeft: "auto", display: "flex", alignItems: "center", gap: 8, color: "var(--muted)", fontSize: 12 }}>
        {visible && <span style={{ display: "inline-flex", alignItems: "center", gap: 5 }}><RefreshCw size={12} className={loading ? "spin" : ""} /> auto-refreshing · 5s</span>}
        <button className="iconbtn" title="Refresh now" onClick={() => loadRef.current()}><RefreshCw size={15} /></button>
        <button className={"iconbtn" + (showRunner ? " on" : "")} title="Run a kubectl command" onClick={() => setShowRunner((v) => !v)}><SquareTerminal size={15} /></button>
      </div>
    </div>
    <div className="ktabs">{RESOURCES.map((r) => <button key={r.id} className={"ktab" + (resource === r.id ? " on" : "")} onClick={() => setResource(r.id)}>{r.icon}{r.label}</button>)}</div>
    <div className="ft">
      <div className="row h krow" style={{ gridTemplateColumns: gridCols, minWidth: gridMinWidth }}>{cols.map((c, i) => <span key={c.key} className="kcolh">{c.label.toUpperCase()}<i className="kresizer" onMouseDown={startResize(i)} /></span>)}</div>
      {listErr && <div className="errbox" style={{ margin: 12 }}>{listErr}</div>}
      {!listErr && rows.map((r, i) => <div key={r.name ?? i} className={"row krow" + (DESCRIBABLE.has(resource) && selected?.resource === resource && selected.row.name === r.name ? " sel" : "")} style={{ gridTemplateColumns: gridCols, minWidth: gridMinWidth }}
        onClick={() => DESCRIBABLE.has(resource) && setSelected({ resource, row: r })}>
        {cols.map((c) => <span key={c.key} className="m" title={typeof r[c.key] === "string" ? r[c.key] : undefined} style={c.key === "name" || c.key === "message" ? { color: "var(--text)" } : undefined}>{fmtVal(resource, r, c.key)}</span>)}
      </div>)}
      {!listErr && loading && rows.length === 0 && <div className="center" style={{ padding: 30 }}><Loader2 size={20} className="spin" /></div>}
      {!listErr && !loading && rows.length === 0 && <div className="empty">No {resource} found.</div>}
    </div>
    {showRunner && conn.current && <KubectlRunner conn={conn.current} context={context} close={() => setShowRunner(false)} />}
    {selected && conn.current && (selected.resource === "pods"
      ? <PodDrawer key={"pods:" + selected.row.namespace + "/" + selected.row.name} host={host} conn={conn.current} context={context} namespace={selected.row.namespace} pod={selected.row} azure={azureInfo} close={() => setSelected(null)} />
      : <DescribeDrawer key={selected.resource + ":" + (selected.row.namespace ?? "") + "/" + selected.row.name} conn={conn.current} context={context} resource={selected.resource} namespace={selected.row.namespace ?? ""} name={selected.row.name} close={() => setSelected(null)} />)}
  </div>);
}
