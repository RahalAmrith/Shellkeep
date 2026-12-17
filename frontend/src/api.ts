import { Call, Stream, JSONStream, Events } from "@wailsio/runtime";
export { Events };

export type Host = { id: string; label: string; addr: string; port: number; user: string; auth: "password" | "key" | "agent" | "entra"; keyPath: string; keyMode: "path" | "paste"; color: string; os: string; icon: string; tags: string[]; jump: string[]; hasSecret: boolean; hasKeyData: boolean; lastUsed: number; groupId: string; jumpMode: "custom" | "direct" | "inherit" };
export type HostInput = Host & { secret: string; keyData: string };
export type Entry = { name: string; size: number; mode: string; modTime: number; isDir: boolean; isLink: boolean };
export type Prompt = { id: string; kind: "hostkey" | "hostkey-changed" | "password" | "passphrase"; host: string; keyType?: string; fp?: string; oldFp?: string; text?: string };
export type Hop = { hop: number; total: number; name: string; state: "connecting" | "ok" | "error"; ms?: number; err?: string };
export type AzStatus = { found: boolean; version: string; sshExt: string; loggedIn: boolean; cloud: string; code: string; detail: string };
export type Snippet = { id: string; name: string; body: string; tags: string[]; danger: string[] };
export type Forward = { id: string; name: string; kind: "L" | "R" | "D"; hostId: string; bindAddr: string; bindPort: number; destHost: string; destPort: number; state: "stopped" | "starting" | "running" | "error"; err?: string; bytesIn: number; bytesOut: number; conns: number };
export type Group = { id: string; name: string; color: string; jump: string[]; parentId: string; jumpMode: "custom" | "direct" | "inherit" };
export type ConnRecord = { id: number; hostId: string; hostLabel: string; kind: "terminal" | "sftp" | "kubernetes" | "kubernetes-exec" | "kubernetes-azure" | "kubernetes-azure-exec"; started: number; ended: number; status: "ok" | "failed"; detail: string };
export type CmdRecord = { id: number; hostId: string; cmd: string; count: number; lastUsed: number };
export type VaultStatus = { unlocked: boolean; path: string; exists: boolean; defaultPath: string; autoLockMin: number; saveError: string };
export type TransferResult = { counts: Record<string, number>; skipped?: Record<string, number> };
export type UpdateInfo = { current: string; latest: string; available: boolean; notes: string; url: string; published: string };
export type KnownHost = { hostPort: string; keyType: string; fp: string; firstSeen: number };

const call = <T,>(m: string, ...a: unknown[]) => Call.ByName("main." + m, ...a) as unknown as Promise<T>;
export const api = {
  hosts: () => call<Host[]>("HostService.List"),
  save: (h: HostInput) => call<Host>("HostService.Save", h),
  remove: (id: string) => call<void>("HostService.Delete", id),
  duplicate: (id: string) => call<Host>("HostService.Duplicate", id),
  importSSHConfig: (path: string) => call<{ imported: number; skipped: string[]; notes: string[] }>("HostService.ImportSSHConfig", path),
  known: () => call<KnownHost[]>("HostService.KnownHosts"),
  forget: (hp: string, kt: string) => call<void>("HostService.ForgetKnownHost", hp, kt),
  info: () => call<{ dataDir: string; masterKeyInFile: boolean; home: string }>("HostService.Info"),
  localHome: () => call<string>("LocalService.Home"),
  localList: (p: string) => call<{ path: string; entries: Entry[]; parent: string }>("LocalService.List", p),
  snippets: () => call<Snippet[]>("SnippetService.List"),
  saveSnippet: (s: Partial<Snippet>) => call<Snippet>("SnippetService.Save", s),
  deleteSnippet: (id: string) => call<void>("SnippetService.Delete", id),
  forwards: () => call<Forward[]>("ForwardService.List"),
  saveForward: (f: Partial<Forward>) => call<Forward>("ForwardService.Save", f),
  deleteForward: (id: string) => call<void>("ForwardService.Delete", id),
  startForward: (id: string) => call<void>("ForwardService.Start", id),
  stopForward: (id: string) => call<void>("ForwardService.Stop", id),
  groups: () => call<Group[]>("GroupService.List"),
  saveGroup: (g: Partial<Group>) => call<Group>("GroupService.Save", g),
  deleteGroup: (id: string) => call<void>("GroupService.Delete", id),
  connections: (n = 200) => call<ConnRecord[]>("HistoryService.Connections", n),
  clearConnections: () => call<void>("HistoryService.ClearConnections"),
  commands: (q = "", n = 500) => call<CmdRecord[]>("HistoryService.Commands", q, n),
  recordCommand: (hostId: string, cmd: string) => call<void>("HistoryService.RecordCommand", hostId, cmd),
  suggest: (hostId: string, prefix: string) => call<string[]>("HistoryService.Suggest", hostId, prefix, 5),
  deleteCommand: (id: number) => call<void>("HistoryService.DeleteCommand", id),
  clearCommands: () => call<void>("HistoryService.ClearCommands"),
  historyEnabled: () => call<boolean>("HistoryService.Enabled"),
  setHistoryEnabled: (on: boolean) => call<void>("HistoryService.SetEnabled", on),
  vaultStatus: () => call<VaultStatus>("VaultService.Status"),
  vaultUnlock: (path: string, pw: string) => call<void>("VaultService.Unlock", path, pw),
  vaultCreate: (path: string, pw: string) => call<void>("VaultService.Create", path, pw),
  vaultLock: () => call<void>("VaultService.Lock"),
  vaultChangePassword: (o: string, n: string) => call<void>("VaultService.ChangePassword", o, n),
  vaultSetAutoLock: (m: number) => call<void>("VaultService.SetAutoLock", m),
  pickOpen: (title: string) => call<string>("VaultService.PickOpen", title),
  pickSave: (title: string, name: string) => call<string>("VaultService.PickSave", title, name),
  exportVault: (o: { path: string; password: string; includeCredentials: boolean; includeKnownHosts: boolean }) => call<TransferResult>("VaultService.Export", o),
  importVault: (path: string, pw: string, overwrite: boolean) => call<TransferResult>("VaultService.Import", path, pw, overwrite),
  exportName: () => call<string>("VaultService.SuggestExportName"),
  appVersion: () => call<string>("UpdateService.Version"),
  checkUpdate: () => call<UpdateInfo>("UpdateService.Check"),
  openRelease: (url: string) => call<void>("UpdateService.OpenReleasePage", url),
  azStatus: () => call<AzStatus>("AzureService.Status"),
  azLogin: () => call<void>("AzureService.Login"),
  azInstallExt: () => call<void>("AzureService.InstallSSHExtension"),
};
export const errMsg = (e: unknown) => (e instanceof Error ? e.message : typeof e === "string" ? e : JSON.stringify(e));

// ---- terminal stream ----
const enc = new TextEncoder();
const frame = (t: number, body: Uint8Array) => { const b = new Uint8Array(1 + body.length); b[0] = t; b.set(body, 1); return b; };
export type TermStatus = { t: "hop"; hop: Hop } | { t: "prompt"; prompt: Prompt } | { t: "ready" } | { t: "error"; msg: string } | { t: "closed" };

export class TermConn {
  private s: any;
  constructor(hostId: string, cols: number, rows: number, h: { status: (s: TermStatus) => void; data: (d: Uint8Array) => void; close: () => void }) {
    this.s = Stream("term");
    this.s.binaryType = "arraybuffer";
    this.s.onopen = () => this.s.send(frame(10, enc.encode(JSON.stringify({ hostId, cols, rows }))));
    this.s.onmessage = (ev: MessageEvent) => {
      const d = new Uint8Array(ev.data as ArrayBuffer);
      if (d[0] === 0) h.data(d.subarray(1));
      else { try { h.status(JSON.parse(new TextDecoder().decode(d.subarray(1)))); } catch { /* ignore */ } }
    };
    this.s.onclose = () => h.close();
  }
  input(s: string) { this.s.send(frame(0, enc.encode(s))); }
  ack(n: number) { const b = new Uint8Array(4); new DataView(b.buffer).setUint32(0, n); this.s.send(frame(1, b)); }
  resize(c: number, r: number) { const b = new Uint8Array(4); const v = new DataView(b.buffer); v.setUint16(0, c); v.setUint16(2, r); this.s.send(frame(2, b)); }
  reply(r: { id: string; accept: boolean; value: string }) { this.s.send(frame(11, enc.encode(JSON.stringify(r)))); }
  close() { try { this.s.close(); } catch { /* ignore */ } }
}

// ---- sftp stream ----
export class SftpConn {
  private s: any; private n = 0; private pend = new Map<number, { res: (v: any) => void; rej: (e: Error) => void }>();
  onProgress: (p: { id: number; bytes: number; total: number; name: string }) => void = () => {};
  constructor(hostId: string, h: { status: (s: any) => void }) {
    this.s = JSONStream("sftp");
    this.s.onopen = () => this.s.send({ t: "open", hostId });
    this.s.onmessage = (ev: MessageEvent) => {
      const m = ev.data;
      if (m.t === "res") { const p = this.pend.get(m.id); if (p) { this.pend.delete(m.id); m.ok ? p.res(m.data) : p.rej(new Error(m.err)); } }
      else if (m.t === "progress") this.onProgress(m);
      else h.status(m);
    };
  }
  req<T = any>(op: string, path: string, to = ""): Promise<T> & { id: number } {
    const id = ++this.n;
    const p = new Promise<T>((res, rej) => { this.pend.set(id, { res, rej }); this.s.send({ t: "req", id, op, path, to }); }) as Promise<T> & { id: number };
    p.id = id; return p;
  }
  reply(r: { id: string; accept: boolean; value: string }) { this.s.send({ t: "reply", reply: r }); }
  close() { try { this.s.close(); } catch { /* ignore */ } }
}

// ---- kubernetes stream ----
export type KubePod = { name: string; namespace: string; ready: string; status: string; restarts: number; node: string; containers: string[]; createdAt: number };
export type KubeDeployment = { name: string; namespace: string; ready: string; upToDate: number; available: number; createdAt: number };
export type KubeService = { name: string; namespace: string; type: string; clusterIP: string; externalIP: string; ports: string; createdAt: number };
export type KubeNode = { name: string; status: string; roles: string; version: string; cpu: string; memory: string; createdAt: number };
export type KubeEvent = { type: string; reason: string; object: string; message: string; count: number; lastSeen: number };
export type KubeResource = "pods" | "deployments" | "services" | "nodes" | "events";
export type AKSCluster = { name: string; resourceGroup: string; subscriptionId: string; subscriptionName: string };
export type KubeStatus =
  | { t: "hop"; hop: Hop }
  | { t: "prompt"; prompt: Prompt }
  | { t: "ready"; namespaces: string[]; currentContext: string; source?: "remote" | "azure"; resourceGroup?: string; cluster?: string; subscription?: string }
  | { t: "unavailable"; reason: string; detail: string }
  | { t: "error"; msg: string };

export class KubeConn {
  private s: any; private n = 0; private pend = new Map<number, { res: (v: any) => void; rej: (e: Error) => void }>();
  constructor(hostId: string, context: string, h: { status: (s: KubeStatus) => void }) {
    this.s = JSONStream("kube");
    this.s.onopen = () => this.s.send({ t: "open", hostId, context });
    this.s.onmessage = (ev: MessageEvent) => {
      const m = ev.data;
      if (m.t === "res") { const p = this.pend.get(m.id); if (p) { this.pend.delete(m.id); m.ok ? p.res(m.data) : p.rej(new Error(m.err)); } }
      else h.status(m);
    };
  }
  private req<T = any>(op: string, extra: Record<string, unknown> = {}): Promise<T> {
    const id = ++this.n;
    return new Promise<T>((res, rej) => { this.pend.set(id, { res, rej }); this.s.send({ t: "req", id, op, ...extra }); });
  }
  contexts() { return this.req<{ contexts: string[] }>("contexts"); }
  namespaces(context: string) { return this.req<{ namespaces: string[] }>("namespaces", { context }); }
  list<T>(resource: KubeResource, namespace: string, context: string) { return this.req<{ items: T[] }>("list", { resource, namespace, context }); }
  describe(resource: KubeResource, name: string, namespace: string, context: string) { return this.req<{ text: string }>("describe", { resource, name, namespace, context }); }
  logs(name: string, namespace: string, container: string, context: string) { return this.req<{ text: string }>("logs", { name, namespace, container, context }); }
  azureClusters() { return this.req<{ clusters: AKSCluster[] }>("azure-clusters"); }
  azureConnect(resourceGroup: string, cluster: string, subscription: string) { return this.req<{ ok: boolean }>("azure-connect", { resourceGroup, cluster, subscription }); }
  run(args: string, context: string) { return this.req<{ text: string }>("run", { args, context }); }
  reply(r: { id: string; accept: boolean; value: string }) { this.s.send({ t: "reply", reply: r }); }
  close() { try { this.s.close(); } catch { /* ignore */ } }
}

// ---- kubernetes pod exec (shell into a pod) stream ----
export class KubeExecConn {
  private s: any;
  constructor(o: { hostId: string; context: string; namespace: string; pod: string; container: string; shell: "bash" | "sh"; cols: number; rows: number }, h: { status: (s: TermStatus) => void; data: (d: Uint8Array) => void; close: () => void }) {
    this.s = Stream("kubeexec");
    this.s.binaryType = "arraybuffer";
    this.s.onopen = () => this.s.send(frame(10, enc.encode(JSON.stringify(o))));
    this.s.onmessage = (ev: MessageEvent) => {
      const d = new Uint8Array(ev.data as ArrayBuffer);
      if (d[0] === 0) h.data(d.subarray(1));
      else { try { h.status(JSON.parse(new TextDecoder().decode(d.subarray(1)))); } catch { /* ignore */ } }
    };
    this.s.onclose = () => h.close();
  }
  input(s: string) { this.s.send(frame(0, enc.encode(s))); }
  ack(n: number) { const b = new Uint8Array(4); new DataView(b.buffer).setUint32(0, n); this.s.send(frame(1, b)); }
  resize(c: number, r: number) { const b = new Uint8Array(4); const v = new DataView(b.buffer); v.setUint16(0, c); v.setUint16(2, r); this.s.send(frame(2, b)); }
  close() { try { this.s.close(); } catch { /* ignore */ } }
}

// ---- kubernetes pod exec via the local Azure CLI (tier 2: no kubectl on the remote host) ----
export class KubeAzureExecConn {
  private s: any;
  constructor(o: { hostId: string; resourceGroup: string; cluster: string; subscription: string; namespace: string; pod: string; container: string; shell: "bash" | "sh"; cols: number; rows: number }, h: { status: (s: TermStatus) => void; data: (d: Uint8Array) => void; close: () => void }) {
    this.s = Stream("kubeazureexec");
    this.s.binaryType = "arraybuffer";
    this.s.onopen = () => this.s.send(frame(10, enc.encode(JSON.stringify(o))));
    this.s.onmessage = (ev: MessageEvent) => {
      const d = new Uint8Array(ev.data as ArrayBuffer);
      if (d[0] === 0) h.data(d.subarray(1));
      else { try { h.status(JSON.parse(new TextDecoder().decode(d.subarray(1)))); } catch { /* ignore */ } }
    };
    this.s.onclose = () => h.close();
  }
  input(s: string) { this.s.send(frame(0, enc.encode(s))); }
  ack(n: number) { const b = new Uint8Array(4); new DataView(b.buffer).setUint32(0, n); this.s.send(frame(1, b)); }
  resize(c: number, r: number) { const b = new Uint8Array(4); const v = new DataView(b.buffer); v.setUint16(0, c); v.setUint16(2, r); this.s.send(frame(2, b)); }
  close() { try { this.s.close(); } catch { /* ignore */ } }
}
