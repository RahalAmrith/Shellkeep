import { Terminal, type ITheme } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { WebglAddon } from "@xterm/addon-webgl";
import { TermConn, api, type Host, type Hop, type Prompt } from "./api";
import { LineTracker } from "./lineTracker";
import { getSettings, isMac } from "./prefs";

// A TermSession owns the xterm instance + SSH stream for one pane. It lives in a module-level
// registry, NOT in a React component, so panes can be moved between tabs/splits (re-parenting the
// DOM node) without ever dropping the running shell.
export type SessionState = { phase: "connecting" | "ready" | "error" | "closed"; hops: Hop[]; prompt: Prompt | null; err: string; histErr: string };

export class TermSession {
  readonly id: string; host: Host;
  term: Terminal; fit = new FitAddon(); conn: TermConn | null = null; tracker: LineTracker;
  state: SessionState = { phase: "connecting", hops: [], prompt: null, err: "", histErr: "" };
  ver = 0; el: HTMLDivElement = document.createElement("div"); private opened = false;
  line = { buf: "", valid: true };
  inputHook: ((id: string, d: string) => void) | null = null;
  lineHook: (() => void) | null = null; keyHook: ((ev: KeyboardEvent) => boolean) | null = null;
  private subs = new Set<() => void>(); private disposed = false;

  constructor(id: string, host: Host, theme: ITheme, fontSize: number) {
    this.id = id; this.host = host;
    this.el.style.cssText = "width:100%;height:100%";
    this.term = new Terminal({ fontFamily: '"JetBrains Mono", Menlo, Consolas, monospace', fontSize, cursorBlink: true, scrollback: 5000, theme });
    this.term.loadAddon(this.fit);
    this.tracker = new LineTracker({
      alt: () => this.term.buffer.active.type === "alternate",
      row: () => { const b = this.term.buffer.active; return b.getLine(b.baseY + b.cursorY)?.translateToString(true) ?? ""; },
      record: (cmd) => { api.recordCommand(this.host.id, cmd).then(() => this.patch({ histErr: "" })).catch((e) => this.patch({ histErr: String(e?.message ?? e) })); },
      changed: () => { this.line = { buf: this.tracker.buf, valid: this.tracker.valid }; this.lineHook?.(); },
    });
    this.term.attachCustomKeyEventHandler((ev) => {
      // Windows/Linux, "ctrlshift" mode: Ctrl+Shift+C / Ctrl+Shift+V (plain Ctrl+C stays SIGINT). macOS uses Cmd+C/V natively.
      if (!isMac && getSettings().copyMode === "ctrlshift" && ev.ctrlKey && ev.shiftKey && !ev.altKey && !ev.metaKey) {
        const k = ev.key.toLowerCase();
        if (k === "c" || k === "v") {
          ev.preventDefault();
          if (ev.type === "keydown") { if (k === "c") this.copySelection(); else this.pasteClipboard(); }
          return false;
        }
      }
      return this.keyHook ? this.keyHook(ev) : true;
    });
    // "select" mode: finishing a selection copies it; right-click pastes.
    this.el.addEventListener("mouseup", () => { if (!isMac && getSettings().copyMode === "select") this.copySelection(); });
    this.el.addEventListener("contextmenu", (ev) => {
      if (isMac || getSettings().copyMode !== "select") return;
      ev.preventDefault(); this.pasteClipboard();
    });
    this.term.onData((x) => { this.tracker.feed(x); if (this.inputHook) this.inputHook(this.id, x); else this.conn?.input(x); });
    this.connect();
  }
  subscribe = (f: () => void) => { this.subs.add(f); return () => { this.subs.delete(f); }; };
  patch(p: Partial<SessionState>) { this.state = { ...this.state, ...p }; this.ver++; this.subs.forEach((f) => f()); }

  connect() {
    this.conn?.close();
    this.patch({ phase: "connecting", hops: [], prompt: null, err: "" });
    this.tracker.buf = ""; this.tracker.valid = true;
    let pend = 0;
    const c = new TermConn(this.host.id, this.term.cols, this.term.rows, {
      data: (d) => { const n = d.length; this.term.write(d, () => { pend += n; if (pend >= 32768) { c.ack(pend); pend = 0; } }); },
      status: (s) => {
        if (s.t === "hop") { const h = [...this.state.hops]; h[s.hop.hop] = s.hop; this.patch({ hops: h }); }
        else if (s.t === "prompt") this.patch({ prompt: s.prompt });
        else if (s.t === "ready") { this.patch({ phase: "ready", prompt: null }); setTimeout(() => { this.refit(); this.term.focus(); }, 0); }
        else if (s.t === "error") this.patch({ phase: "error", err: s.msg, prompt: null });
        else if (s.t === "closed") this.patch({ phase: "closed" });
      },
      close: () => {},
    });
    this.conn = c;
  }
  reply(accept: boolean, value: string) { const p = this.state.prompt; if (p) this.conn?.reply({ id: p.id, accept, value }); this.patch({ prompt: null }); }
  input(s: string) { this.conn?.input(s); }
  copySelection() { const t = this.term.getSelection(); if (t) navigator.clipboard.writeText(t).catch(() => {}); }
  pasteClipboard() { navigator.clipboard.readText().then((t) => { if (t) this.term.paste(t); }).catch(() => {}); }

  // Mount into a container (re-parenting if it was mounted elsewhere).
  attach(parent: HTMLElement) {
    if (this.disposed) return;
    parent.appendChild(this.el);
    if (!this.opened) {
      this.term.open(this.el); this.opened = true;
      try { const gl = new WebglAddon(); gl.onContextLoss(() => gl.dispose()); this.term.loadAddon(gl); } catch { /* DOM renderer fallback */ }
    }
    this.refit();
  }
  detachIf(parent: HTMLElement) { if (this.el.parentElement === parent) parent.removeChild(this.el); }
  refit() {
    if (!this.opened || !this.el.parentElement || this.el.parentElement.clientWidth < 20) return;
    try { this.fit.fit(); this.conn?.resize(this.term.cols, this.term.rows); } catch { /* hidden */ }
  }
  setPrefs(theme: ITheme, fontSize: number) {
    this.term.options.theme = { ...theme }; // fresh object so xterm always re-applies it
    try { this.term.clearTextureAtlas(); } catch { /* DOM renderer */ }
    if (this.term.options.fontSize !== fontSize) { this.term.options.fontSize = fontSize; this.refit(); }
    this.term.refresh(0, Math.max(0, this.term.rows - 1));
  }
  dispose() { this.disposed = true; this.conn?.close(); this.term.dispose(); this.el.remove(); registry.delete(this.id); this.subs.clear(); }
}

const registry = new Map<string, TermSession>();
export const getSession = (id: string) => registry.get(id);
export function createSession(id: string, host: Host, theme: ITheme, fontSize: number) {
  const s = new TermSession(id, host, theme, fontSize); registry.set(id, s); return s;
}
export const disposeSession = (id: string) => registry.get(id)?.dispose();
