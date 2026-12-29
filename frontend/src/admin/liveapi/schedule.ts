import type { ApexMap, ApexRound, BanReport, LiveIndex, Plan } from "./types";

export function mapLegend(index: LiveIndex, ref: string, fallback = ref) {
  const key = (v: string) =>
    v
      .trim()
      .replace(/[\s_-]/g, "")
      .toLowerCase();
  const match = index.legends.find((l) =>
    [l.key, l.en, l.name].some((value) => key(value) === key(ref) || key(value) === key(fallback)),
  );
  return match?.name || fallback;
}

export function proposedBans(round: ApexRound, report?: BanReport) {
  if (round.manual) return round.bans;
  if (!report?.canApply || !Array.isArray(report.bans) || report.problem || report.warnings?.length)
    return undefined;
  return report.bans;
}

export function normalizePlan(plan: Plan): Plan {
  return {
    ...plan,
    slots: plan.slots.map((t) => ({ ...t, name: t.name.trim() })),
    rounds: plan.rounds.map((r) => ({
      ...r,
      bans: r.manual ? r.bans : [],
      reason: r.manual ? r.reason.trim() : "",
    })),
  };
}

export function manualIssue(round: ApexRound) {
  if (!round.manual) return "";
  const reason = round.reason.trim();
  if (!reason || [...reason].length > 100 || /[\p{Cc}\p{Cf}]/u.test(reason))
    return "请填写 1 至 100 字的人工调整原因";
  return "";
}

export function roundTemplate(playlist: string): ApexRound {
  return { playlist, manual: false, bans: [], reason: "" };
}

export function repeatMaps(maps: ApexMap[], count: number) {
  return Array.from({ length: count }, (_, i) =>
    roundTemplate(maps[Math.floor((i * maps.length) / count)].playlist),
  );
}

export function rosterChanges(plan: Plan, suggested: Plan["slots"]) {
  const old = new Set(plan.slots.map((t) => t.teamId));
  const next = new Set(suggested.map((t) => t.teamId));
  return {
    newSlots: suggested.filter((t) => !old.has(t.teamId)),
    removed: plan.slots.filter((t) => !next.has(t.teamId)),
  };
}
