import type { ApexMap, ApexSlot, RosterTeam } from "./types";

export const slotNumbers = Array.from({ length: 20 }, (_, i) => i + 1);

// 队号是房间里的固定位置。换号时队名和所有地图的选点都跟着报名队伍走。
export function moveTeam(slots: ApexSlot[], teamId: string, target: number): ApexSlot[] {
  const source = slots.find((t) => t.teamId === teamId);
  if (!source || source.slot === target || !slotNumbers.includes(target)) return slots;
  return slots.map((t) => {
    if (t === source) return { ...t, slot: target };
    if (t.slot === target) return { ...t, slot: source.slot };
    return t;
  });
}

// 站内按地图选点，房间按模式存储。电力区昼夜共用底图，但允许分别编辑。
export function currentSpot(team: ApexSlot, map: ApexMap) {
  return team.spots?.[map.playlist] || "";
}

function withSpot(team: ApexSlot, map: ApexMap, id: string): ApexSlot {
  if (currentSpot(team, map) === id) return team;
  const spots = { ...team.spots };
  if (id) spots[map.playlist] = id;
  else delete spots[map.playlist];
  return { ...team, spots };
}

export function pickSpot(slots: ApexSlot[], map: ApexMap, teamId: string, id: string): ApexSlot[] {
  const team = slots.find((t) => t.teamId === teamId);
  if (!team || currentSpot(team, map) === id) return slots;
  if (id && (!map.spots.some((s) => s.id === id) || slots.some((t) => currentSpot(t, map) === id))) return slots;
  return slots.map((t) => (t === team ? withSpot(t, map, id) : t));
}

export function fillMissing(slots: ApexSlot[], map: ApexMap, random = Math.random): ApexSlot[] {
  const taken = new Set(slots.map((t) => currentSpot(t, map)));
  const free = map.spots.filter((s) => !taken.has(s.id));
  return slots.map((t) => {
    if (currentSpot(t, map) || !free.length) return t;
    const [spot] = free.splice(Math.floor(random() * free.length), 1);
    return withSpot(t, map, spot.id);
  });
}

const nameKey = (s: string) => s.trim().normalize("NFKC").toLowerCase();

function spotError(team: ApexSlot, slots: ApexSlot[], map: ApexMap) {
  const id = currentSpot(team, map);
  if (!id) return "";
  if (!map.spots.some((s) => s.id === id)) return "落点不属于本图，请重新选择";
  const owner = slots.find((t) => t !== team && currentSpot(t, map) === id);
  return owner ? `落点与第 ${owner.slot} 队重复` : "";
}

export function rowErrors(team: ApexSlot, slots: ApexSlot[], map: ApexMap) {
  const other = slots.filter((t) => t !== team);
  const errors: { slot?: string; name?: string; spot?: string } = {};
  if (!slotNumbers.includes(team.slot) || other.some((t) => t.slot === team.slot)) {
    errors.slot = "队号无效或重复";
  }
  if (!team.name.trim() || [...team.name.trim()].length > 16 || /[\p{Cc}\p{Cf}]/u.test(team.name)) {
    errors.name = "短名需为 1–16 个可见字符";
  } else {
    const match = other.find((t) => nameKey(t.name) === nameKey(team.name));
    if (match) errors.name = `短名与第 ${match.slot} 队重复`;
  }
  const problem = spotError(team, slots, map);
  if (problem) errors.spot = problem;
  return errors;
}

export function rosterIssues(slots: ApexSlot[], map: ApexMap): string[] {
  return slots.flatMap((t) => Object.values(rowErrors(t, slots, map)).map((msg) => `第 ${t.slot} 队${msg}`));
}

// 先合成完整的本图草稿再检查冲突，允许两队互换站内落点，保留未参与选点队伍的手选。
export function previewSync(slots: ApexSlot[], roster: RosterTeam[], map: ApexMap) {
  const site = new Map(roster.map((t) => [t.teamId, t.picks?.[map.id]]));
  const changes: { teamId: string; slot: number; from: string; to: string }[] = [];
  const next = slots.map((t) => {
    const from = currentSpot(t, map);
    const to = site.get(t.teamId);
    if (!to || to === from) return t;
    changes.push({ teamId: t.teamId, slot: t.slot, from, to });
    return withSpot(t, map, to);
  });
  let error = "";
  for (const t of next) {
    const problem = spotError(t, next, map);
    if (problem) {
      error = `第 ${t.slot} 队${problem}。请先处理冲突。`;
      break;
    }
  }
  changes.sort((a, b) => a.slot - b.slot);
  return { next, changes, error };
}
