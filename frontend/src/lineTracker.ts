// Tracks what the user has typed on the current shell line (best effort) so we can
// record commands and offer history suggestions. Never records when the terminal is
// in the alternate screen (vim, less…), when the line looks like a password prompt,
// or when the user started the line with a space (HISTCONTROL-style opt-out).
export type TrackerDeps = { alt: () => boolean; row: () => string; record: (cmd: string) => void; changed: () => void };

export class LineTracker {
  buf = ""; valid = true;
  private d: TrackerDeps;
  constructor(d: TrackerDeps) { this.d = d; }
  private reset(valid = true) { this.buf = ""; this.valid = valid; }
  feed(x: string) {
    if (x.startsWith("\x1b")) { this.escape(x); return; }
    if (x.length > 1) { for (const ch of x) this.key(ch === "\n" ? "\r" : ch); return; }
    this.key(x);
  }
  private escape(x: string) {
    const m = x.match(/^\x1b\[200~([\s\S]*?)(?:\x1b\[201~)?$/); // bracketed paste
    if (m) {
      if (/[\r\n]/.test(m[1])) { this.reset(false); this.d.changed(); return; } // multi-line paste: do not guess
      this.buf += m[1]; this.d.changed(); return;
    }
    this.valid = false; this.d.changed(); // arrows, home/end, etc. → we no longer know the line
  }
  private key(x: string) {
    if (this.d.alt()) { this.valid = false; this.d.changed(); return; }
    if (x === "\r") {
      const cmd = this.buf.trim(); const row = this.d.row();
      const asksSecret = /(password|passphrase|passcode|verification code|otp|token)[^\n]{0,40}[:?]\s*$/i.test(row) && !row.trimEnd().endsWith(cmd);
      if (this.valid && cmd && !asksSecret && !this.buf.startsWith(" ")) this.d.record(cmd);
      this.reset(); this.d.changed(); return;
    }
    if (x === "\x7f") { this.buf = this.buf.slice(0, -1); this.d.changed(); return; }
    if ("\x03\x04\x15\x0b\x17".includes(x)) { this.reset(); this.d.changed(); return; }
    if (x === "\t") { this.valid = false; this.d.changed(); return; }
    if (x >= " " && !/[\x00-\x1f]/.test(x)) { this.buf += x; this.d.changed(); }
  }
}
