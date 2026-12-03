import { test } from "node:test";
import assert from "node:assert/strict";
import { LineTracker } from "./lineTracker.ts";

const mk = (row = "", alt = false) => { const rec: string[] = []; const t = new LineTracker({ alt: () => alt, row: () => row, record: (c) => rec.push(c), changed: () => {} }); return { t, rec }; };

test("typed keystrokes then Enter record the command", () => { const { t, rec } = mk(); for (const c of "ls -la") t.feed(c); t.feed("\r"); assert.deepEqual(rec, ["ls -la"]); });
test("whole line delivered as one chunk (paste/IME) is recorded", () => { const { t, rec } = mk(); t.feed("echo hi\r"); assert.deepEqual(rec, ["echo hi"]); });
test("LF is treated as Enter", () => { const { t, rec } = mk(); t.feed("echo hi\n"); assert.deepEqual(rec, ["echo hi"]); });
test("backspace edits the buffer", () => { const { t, rec } = mk(); for (const c of "lss") t.feed(c); t.feed("\x7f"); t.feed("\r"); assert.deepEqual(rec, ["ls"]); });
test("arrow keys invalidate the line (history recall) – nothing recorded", () => { const { t, rec } = mk(); t.feed("\x1b[A"); t.feed("\r"); assert.deepEqual(rec, []); t.feed("ok\r"); assert.deepEqual(rec, ["ok"]); });
test("tab completion invalidates the line", () => { const { t, rec } = mk(); t.feed("ca"); t.feed("\t"); t.feed("\r"); assert.deepEqual(rec, []); });
test("Ctrl-C clears the line", () => { const { t, rec } = mk(); t.feed("rm"); t.feed("\x03"); t.feed("ls\r"); assert.deepEqual(rec, ["ls"]); });
test("password prompt is never recorded", () => { const { t, rec } = mk("[sudo] password for tester: "); t.feed("hunter2\r"); assert.deepEqual(rec, []); });
test("passphrase prompt is never recorded", () => { const { t, rec } = mk("Enter passphrase for key '/home/u/.ssh/id': "); t.feed("s3cret\r"); assert.deepEqual(rec, []); });
test("normal line that merely contains the word password IS recorded", () => { const { t, rec } = mk("$ passwd-check --user bob"); t.feed("passwd-check --user bob\r"); assert.deepEqual(rec, ["passwd-check --user bob"]); });
test("alternate screen (vim) is never recorded", () => { const { t, rec } = mk("", true); t.feed(":wq\r"); assert.deepEqual(rec, []); });
test("leading space opts out", () => { const { t, rec } = mk(); t.feed(" secret-cmd\r"); assert.deepEqual(rec, []); });
test("single-line bracketed paste is tracked, multi-line is not", () => { const a = mk(); a.t.feed("\x1b[200~git status\x1b[201~"); a.t.feed("\r"); assert.deepEqual(a.rec, ["git status"]); const b = mk(); b.t.feed("\x1b[200~a\rb\x1b[201~"); b.t.feed("\r"); assert.deepEqual(b.rec, []); });
