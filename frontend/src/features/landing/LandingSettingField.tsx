import { Select } from "@/components/ui/form";
import { formatDateTime } from "@/lib/format";
import { LANDING_MAPS } from "@/lib/maps";
import type { LandingMode, LandingOrder, TournamentView } from "@/lib/types";
import { cn } from "@/lib/utils";

import { FINISH_LEAD, LANDING_MODES, LANDING_ORDERS, orderInfo, TIMEOUT_RULE } from "./meta";

/** 建赛、编辑时的落点设置；字段名和接口一样。 */
export interface LandingSetting {
  landingMode: LandingMode;
  landingMaps: string[];
  landingOrder: LandingOrder;
  landingLead: number;
  landingSeconds: number;
}

export const DEFAULT_LANDING: LandingSetting = {
  landingMode: "ship",
  landingMaps: [],
  landingOrder: "snake",
  landingLead: 60,
  landingSeconds: 60,
};

export function landingSettingOf(source?: Partial<LandingSetting> | null): LandingSetting {
  return {
    landingMode: source?.landingMode || "ship",
    landingMaps: source?.landingMaps ?? [],
    landingOrder: source?.landingOrder || "snake",
    landingLead: source?.landingLead || 60,
    landingSeconds: source?.landingSeconds || 60,
  };
}

const supportsBalanced = (maps: string[]) => maps.length === 3 && new Set(maps).size === 3;
const BALANCED_ERROR = "三图均衡需要正好 3 张不同的地图。请调整地图或改选其他顺位。";

export function landingError(value: LandingSetting): string | null {
  if (value.landingMode === "draft" && value.landingOrder === "balanced" && !supportsBalanced(value.landingMaps)) {
    return BALANCED_ERROR;
  }
  return value.landingMode !== "ship" && value.landingMaps.length === 0 ? "请选择这场比赛打哪几张地图" : null;
}

/** 只挑出改过的几项。 */
export function landingChanges(before: LandingSetting, after: LandingSetting): Partial<LandingSetting> {
  return Object.fromEntries(
    Object.entries(after).filter(([key, value]) => JSON.stringify(value) !== JSON.stringify(before[key as keyof LandingSetting])),
  );
}

const LEADS = [30, 60, 90, 120];
const SECONDS = [30, 40, 60, 90];
const MINUTE = 60_000;

function registrationClose(startsAt: string, deadline?: string | null) {
  return deadline ? Date.parse(deadline) : Date.parse(startsAt) - 180 * MINUTE;
}

type LandingSchedule = Pick<TournamentView, "status" | "startsAt"> &
  Partial<Pick<TournamentView, "registrationClosesAt" | "registrationDeadline">>;

/** 编辑权限按已保存的赛事判断，改期草稿只影响下方时间预览。 */
export function landingSettingsOpen(tournament?: LandingSchedule | null, now = Date.now()) {
  if (tournament?.status === "draft") return true;
  if (tournament?.status !== "registering") return false;
  const deadline = tournament.registrationDeadline || tournament.registrationClosesAt;
  return now < registrationClose(tournament.startsAt, deadline);
}

/** 落点方式：跳伞 / 随机跳点 / 选点（2026-12-16 维护者定的），报名截止后锁定。 */
export function LandingSettingField({
  id,
  value,
  startsAt = "",
  registrationDeadline,
  teams = 20,
  locked = false,
  error,
  onChange,
}: {
  id: string;
  value: LandingSetting;
  startsAt?: string;
  registrationDeadline?: string | null;
  /** 按多少支队算最长要选多久。 */
  teams?: number;
  locked?: boolean;
  error?: string | null;
  onChange: (next: LandingSetting) => void;
}) {
  const { landingMode: mode, landingMaps: maps, landingOrder: order } = value;
  // 临时切换落点方式、替换地图时保留原顺位。只有选点模式需要校验三图均衡。
  const set = (patch: Partial<LandingSetting>) => onChange({ ...value, ...patch });
  const canBalance = supportsBalanced(maps);
  const invalidOrder = order === "balanced" && !canBalance;
  const toggleMap = (map: string) =>
    set({ landingMaps: maps.includes(map) ? maps.filter((item) => item !== map) : [...maps, map] });
  const longest = (teams * maps.length * value.landingSeconds) / 60;
  const start = Date.parse(startsAt);
  const close = registrationClose(startsAt, registrationDeadline);
  const planned = start - value.landingLead * MINUTE;
  const firstTurn = Math.max(planned, close);
  const available = (Number.isFinite(firstTurn) ? (start - firstTurn) / MINUTE : value.landingLead) - FINISH_LEAD;
  const tooLong = longest > available;

  return (
    <fieldset disabled={locked} className="min-w-0 border border-line/70 bg-panel-2/40 px-4 py-3 disabled:opacity-70">
      <legend className="sr-only">落点方式</legend>
      <div className="text-[13px] font-medium text-ink">落点方式</div>
      <div className="mt-2 grid gap-2 sm:grid-cols-3">
        {LANDING_MODES.map((item) => (
          <label
            key={item.value}
            className={cn(
              "flex cursor-pointer items-start gap-2.5 border px-3 py-2.5 transition-colors has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ember/40",
              mode === item.value ? "border-ember bg-ember/10" : "border-line/70 hover:border-line-strong",
            )}
          >
            <input
              type="radio"
              name={`${id}-mode`}
              value={item.value}
              checked={mode === item.value}
              onChange={() => set({ landingMode: item.value })}
              className="mt-0.5 h-4 w-4 shrink-0 accent-[color:var(--accent)]"
            />
            <span>
              <span className="block text-[13px] font-semibold text-ink">{item.label}</span>
              <span className="mt-0.5 block text-[12px] leading-relaxed text-muted">{item.hint}</span>
            </span>
          </label>
        ))}
      </div>

      {mode !== "ship" ? (
        <div className="mt-3">
          <div className="text-[12px] text-muted">打哪几张图，按先后点选</div>
          <div className="mt-1.5 flex flex-wrap gap-2">
            {LANDING_MAPS.map((map) => {
              const index = maps.indexOf(map.id);
              return (
                <button
                  key={map.id}
                  type="button"
                  aria-pressed={index >= 0}
                  onClick={() => toggleMap(map.id)}
                  className={cn(
                    "inline-flex h-9 items-center gap-2 border px-3 text-[13px] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ember/40",
                    index >= 0 ? "border-ember bg-ember/10 text-ink" : "border-line/70 text-muted hover:text-ink",
                  )}
                >
                  {index >= 0 ? <span className="font-bold tabular-nums text-ember">{index + 1}</span> : null}
                  {map.name}
                </button>
              );
            })}
          </div>
          {error && error !== BALANCED_ERROR ? <p className="mt-1.5 text-[12px] text-ember">{error}</p> : null}
        </div>
      ) : null}

      {mode === "draft" ? (
        <>
          <div className="mt-3 grid gap-3 sm:grid-cols-3">
            <div>
              <label htmlFor={`${id}-lead`} className="text-[12px] text-muted">
                计划开选
              </label>
              <Select
                id={`${id}-lead`}
                aria-describedby={`${id}-lead-hint`}
                className="mt-1 h-9"
                value={String(value.landingLead)}
                onChange={(event) => set({ landingLead: Number(event.target.value) })}
              >
                {LEADS.map((minutes) => (
                  <option key={minutes} value={minutes}>
                    开赛前 {minutes >= 60 ? `${minutes / 60} 小时` : `${minutes} 分钟`}
                  </option>
                ))}
              </Select>
            </div>
            <div>
              <label htmlFor={`${id}-seconds`} className="text-[12px] text-muted">
                每队时限
              </label>
              <Select
                id={`${id}-seconds`}
                className="mt-1 h-9"
                value={String(value.landingSeconds)}
                onChange={(event) => set({ landingSeconds: Number(event.target.value) })}
              >
                {SECONDS.map((seconds) => (
                  <option key={seconds} value={seconds}>
                    {seconds} 秒
                  </option>
                ))}
              </Select>
            </div>
            <div>
              <label htmlFor={`${id}-order`} className="text-[12px] text-muted">
                选点顺位
              </label>
              <Select
                id={`${id}-order`}
                className="mt-1 h-9"
                value={order}
                aria-invalid={invalidOrder}
                aria-describedby={`${id}-order-hint`}
                onChange={(event) => set({ landingOrder: event.target.value as LandingOrder })}
              >
                {LANDING_ORDERS.map((item) => (
                  <option key={item.value} value={item.value} disabled={item.value === "balanced" && !canBalance}>
                    {item.label}
                  </option>
                ))}
              </Select>
            </div>
          </div>
          <p
            id={`${id}-lead-hint`}
            className={cn("mt-2 text-[13px] leading-relaxed", available <= 0 ? "text-warning" : "text-muted")}
          >
            若报名截止晚于计划开选时间，选点将推迟到报名截止时开始。开赛前 {FINISH_LEAD} 分钟截止选点，未选落点由系统随机分配。
            {available <= 0
              ? "报名截止时已没有手选时间，请提前截止报名。"
              : Number.isFinite(firstTurn) &&
                `预计 ${formatDateTime(new Date(firstTurn).toISOString())} 开选，可用 ${Math.floor(available)} 分钟。`}
          </p>
          <div id={`${id}-order-hint`} className="mt-2 text-[13px] leading-relaxed text-muted">
            {invalidOrder ? (
              <div role="alert" className="flex flex-wrap items-center gap-x-3 text-warning">
                {BALANCED_ERROR}
                {!locked && (
                  <button type="button" className="min-h-9 text-ink underline underline-offset-4" onClick={() => set({ landingOrder: "snake" })}>
                    改用蛇形选点
                  </button>
                )}
              </div>
            ) : orderInfo(order).hint}
            <p>{TIMEOUT_RULE}</p>
          </div>
          {maps.length > 0 && Number.isInteger(teams) && teams > 0 ? (
            <p className={cn("mt-2 text-[12px]", tooLong ? "text-warning" : "text-muted")}>
              按 {teams} 支队、{maps.length} 轮计算，常规选点最多约 {Math.ceil(longest)} 分钟。
              {tooLong && available > 0 &&
                (close >= planned ? "建议提前截止报名并提前开选，或缩短每队时限。" : "建议提前开始或缩短每队时限。")}
            </p>
          ) : null}
        </>
      ) : null}
      {locked ? <p className="mt-2 text-[12px] text-muted">报名已经截止，不能再改。</p> : null}
    </fieldset>
  );
}
