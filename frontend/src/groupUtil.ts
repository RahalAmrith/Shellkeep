import type { Group, Host } from "./api";
export const byId = (gs: Group[], id: string) => gs.find((g) => g.id === id);
export function pathOf(gs: Group[], id: string): Group[] { const out: Group[] = []; let cur = byId(gs, id); for (let i = 0; cur && i < 32; i++) { out.unshift(cur); cur = byId(gs, cur.parentId); } return out; }
export const pathName = (gs: Group[], id: string) => pathOf(gs, id).map((g) => g.name).join(" / ");
export function descendants(gs: Group[], id: string): Set<string> { const out = new Set<string>([id]); let grew = true; while (grew) { grew = false; for (const g of gs) if (g.parentId && out.has(g.parentId) && !out.has(g.id)) { out.add(g.id); grew = true; } } return out; }
export const hostsIn = (gs: Group[], hs: Host[], id: string) => { const d = descendants(gs, id); return hs.filter((h) => d.has(h.groupId)); };
export function effectiveGroupJump(gs: Group[], id: string): string[] { let cur = byId(gs, id); for (let i = 0; cur && i < 32; i++) { if (cur.jumpMode === "direct") return []; if (cur.jumpMode === "inherit") { cur = byId(gs, cur.parentId); continue; } return cur.jump; } return []; }
