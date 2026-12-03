import { Stream, Events } from "@wailsio/runtime";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { WebglAddon } from "@xterm/addon-webgl";
import "@xterm/xterm/css/xterm.css";

const hud = document.getElementById("hud")!;
const term = new Terminal({ fontFamily: "Menlo, monospace", fontSize: 13, scrollback: 5000, macOptionIsMeta: false });
const fit = new FitAddon();
term.loadAddon(fit);
term.open(document.getElementById("t")!);
let renderer = "dom";
try {
  const gl = new WebglAddon();
  gl.onContextLoss(() => { gl.dispose(); renderer = "dom(after loss)"; });
  term.loadAddon(gl);
  renderer = "webgl";
} catch (e) { renderer = "dom (webgl failed: " + e + ")"; }
fit.fit();

const EV = location.hash.includes("events");
const b64 = (u: Uint8Array) => { let x = ""; for (let i = 0; i < u.length; i += 8192) x += String.fromCharCode(...u.subarray(i, i + 8192)); return btoa(x); };
const s: any = EV ? { send: (b: Uint8Array) => Events.Emit("term-in", b64(b)), binaryType: "" } : Stream("term");
if (!EV) s.binaryType = "arraybuffer";
if (EV) { Events.On("term-out", (e: any) => { const bin = atob(e.data as string); const u = new Uint8Array(bin.length); for (let i = 0; i < bin.length; i++) u[i] = bin.charCodeAt(i); s.onmessage({ data: u.buffer }); }); setTimeout(() => { Events.Emit("term-in", b64(new Uint8Array([100]))); setTimeout(() => s.onopen(), 500); }, 300); }
const enc = new TextEncoder();
function frame(t: number, body: Uint8Array) { const b = new Uint8Array(1 + body.length); b[0] = t; b.set(body, 1); s.send(b); }
function resize() { fit.fit(); const b = new Uint8Array(4); const v = new DataView(b.buffer); v.setUint16(0, term.cols); v.setUint16(2, term.rows); frame(2, b); }
let rx = 0, pendingAck = 0, t0 = 0, benchBytes = 0, benchTail = "", benchDone = false, writeTimes: number[] = [];
const dec = new TextDecoder();
s.onopen = () => { resize(); term.focus(); hud.textContent = "renderer=" + renderer + (EV ? " events" : " stream"); if (location.hash.includes("bench")) setTimeout(bench, 1500); };
s.onmessage = (ev: MessageEvent) => {
  const d = new Uint8Array(ev.data as ArrayBuffer);
  rx += d.length;
  if (t0) { benchBytes += d.length; benchTail = (benchTail + dec.decode(d)).slice(-40); }
  term.write(d, () => { // ACK after xterm has parsed it
    pendingAck += d.length;
    if (pendingAck >= 32768) { const b = new Uint8Array(4); new DataView(b.buffer).setUint32(0, pendingAck); frame(1, b); pendingAck = 0; }
    if (t0 && !benchDone && benchTail.includes("BENCHDONE")) {
      benchDone = true; const el = performance.now() - t0;
      const m = { mode: EV ? "events+base64" : "stream", renderer, bytes: benchBytes, ms: Math.round(el), MBps: +(benchBytes / 1048576 / (el / 1000)).toFixed(2), cols: term.cols, rows: term.rows };
      frame(9, enc.encode(JSON.stringify(m))); hud.textContent = JSON.stringify(m);
    }
  });
};
term.onData((x) => frame(0, enc.encode(x)));
window.addEventListener("resize", resize);
function bench() { t0 = performance.now(); benchBytes = 0; frame(0, enc.encode("seq 1 3000000; echo BENCH''DONE\r")); }
(window as any).bench = bench;
