import { useLayoutEffect, useRef, useState, type FormEvent } from "react";
import { Flag, ChevronsDown, Mic, Search } from "lucide-react";
import { Seo } from "@/components/Seo";
import { EVO_LOGO } from "@/lib/skinIcon";
import { cupTitle, teamLimit } from "./event";
import logo from "./assets/logo.webp";
import heroBg from "./assets/hero.webp";
import zd from "./assets/zd-mark.svg";

// 波 P118.5 起用站点自己的设计语言重写：皮 token（bg-panel/border-line/text-ember）、
// clip-notch 斜切、PageHeader 同款标题——不再是嵌在壳里的蓝白单页。
// 素材原封不动：hero 场景图、杯赛字标 logo、致动 mark、示例名单、报名演示逻辑。
const teams = [
  { tag: "FF", name: "霜火小队", captain: "小雪", players: ["青柠", "阿洛"], color: "#1c61d7" },
  { tag: "MO", name: "橘子汽水", captain: "橙子", players: ["柚子", "乌龙"], color: "#c45313" },
  { tag: "PG", name: "企鹅冲锋队", captain: "冰块", players: ["团子", "阿白"], color: "#097866" },
  { tag: "SN", name: "雪线之上", captain: "松露", players: ["谷雨", "三七"], color: "#6652c7" },
  { tag: "SK", name: "晴空万里", captain: "风铃", players: ["阿飞", "北岛"], color: "#0d79b5" },
  { tag: "ST", name: "星轨列车", captain: "布丁", players: ["洛洛", "蓝莓"], color: "#b2376d" },
];
type Team = (typeof teams)[number];

function Shield({ team, size = "h-10 w-10" }: { team: Team; size?: string }) {
  return (
    <span
      className={`clip-notch-sm flex shrink-0 items-center justify-center font-display text-sm font-bold text-white ${size}`}
      style={{ backgroundColor: team.color }}
    >
      {team.tag}
    </span>
  );
}

function SectionTitle({ id, children }: { id?: string; children: string }) {
  return (
    <div className="mb-4 flex items-baseline gap-3">
      <h2
        id={id}
        className="font-display text-2xl font-bold uppercase tracking-wide text-ink sm:text-3xl"
      >
        {children}
      </h2>
      <span className="h-px flex-1 bg-line/60" aria-hidden />
    </div>
  );
}

function Directory() {
  const [keyword, setKeyword] = useState("");
  const query = keyword.trim().toLowerCase();
  const matches = teams.filter((t) =>
    [t.name, t.tag, t.captain, ...t.players].some((value) => value.toLowerCase().includes(query)),
  );
  return (
    <section id="teams" aria-labelledby="teams-title">
      <SectionTitle id="teams-title">参赛战队</SectionTitle>
      <div className="border border-line/80 bg-panel/50">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-line/60 px-4 py-3">
          <b className="text-sm text-muted" aria-live="polite">
            {query ? "搜索结果" : "示例名单"} · {matches.length} 支战队
          </b>
          <label className="relative flex h-10 w-full max-w-xs items-center">
            <Search className="pointer-events-none absolute left-3 h-4 w-4 text-muted" aria-hidden />
            <input
              aria-label="搜索战队或选手"
              type="search"
              placeholder="搜索战队或选手"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              className="h-full w-full border border-line/80 bg-panel2/70 pl-9 pr-3 text-sm text-ink placeholder:text-muted focus:border-ember focus:outline-none"
            />
          </label>
        </div>
        <div className="divide-y divide-line/50">
          {matches.map((team) => (
            <div
              className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3.5 transition-colors hover:bg-white/5"
              key={team.tag}
            >
              <Shield team={team} />
              <strong className="font-display text-base text-ink">{team.name}</strong>
              <span className="ml-auto flex flex-wrap gap-x-6 gap-y-1 text-xs text-muted">
                <span>
                  队长 <span className="text-ink/90">{team.captain}</span>
                </span>
                <span>
                  队员 <span className="text-ink/90">{team.players.join("、")}</span>
                </span>
              </span>
            </div>
          ))}
          {!matches.length && (
            <p className="px-4 py-6 text-sm text-muted">没有匹配的战队，试试其他关键词。</p>
          )}
        </div>
      </div>
    </section>
  );
}

export default function WorldsEdgeCup() {
  const [applied, setApplied] = useState<Team>();
  const registration = useRef<HTMLFormElement>(null);
  const mine = useRef<HTMLDivElement>(null);
  const changed = useRef(false);
  useLayoutEffect(() => {
    if (!changed.current) {
      window.scrollTo({ top: 0, behavior: "instant" });
      return;
    }
    const target = applied ? mine.current : registration.current;
    target?.focus({ preventScroll: true });
    target?.scrollIntoView({ block: "center" });
  }, [applied]);
  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const tag = new FormData(e.currentTarget).get("squad");
    changed.current = true;
    setApplied(teams.find((t) => t.tag === tag));
  }
  return (
    <div className="space-y-10">
      <Seo title={cupTitle} description="世界尽头电竞俱乐部 × Evo · 世界尽头杯视觉提案" noIndex />

      {/* Hero：hero.webp 场景图打底，杯赛字标压在左侧，底部白浪是提案自带的签名 */}
      <section id="home" className="clip-notch relative overflow-hidden border border-line/70">
        <img
          src={heroBg}
          alt=""
          className="absolute inset-0 h-full w-full object-cover object-right"
          aria-hidden
        />
        <div
          className="absolute inset-0 bg-gradient-to-r from-[#0b1017]/88 via-[#0b1017]/40 to-transparent"
          aria-hidden
        />
        <div className="relative flex min-h-[400px] flex-col items-start justify-center gap-4 px-6 py-14 sm:min-h-[460px] sm:px-12">
          <div className="font-mono text-[12px] uppercase tracking-[0.35em] text-ember">
            世界尽头电竞俱乐部 <b className="text-ink">×</b> Evo
          </div>
          <img src={logo} alt={cupTitle} className="h-32 w-auto drop-shadow-[0_6px_22px_rgba(4,10,20,0.55)] sm:h-44" />
          <p className="font-display text-xl font-bold text-ink sm:text-2xl">
            <strong className="text-ember">{teamLimit}</strong> 支战队，向世界尽头出发！
          </p>
          <button
            type="button"
            id="participate"
            onClick={() =>
              (applied ? mine : registration).current?.scrollIntoView({ block: "center" })
            }
            className="mt-2 inline-flex h-12 items-center gap-2 bg-ember px-6 font-display text-lg font-bold text-[color:var(--on-accent)] transition-transform hover:-translate-y-0.5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ember/40"
          >
            <Flag className="h-5 w-5" aria-hidden />
            <span>{applied ? "查看进度" : "立即报名"}</span>
            <ChevronsDown className="h-5 w-5" aria-hidden />
          </button>
        </div>
        <svg
          className="absolute inset-x-0 bottom-0 h-8 w-full sm:h-10"
          preserveAspectRatio="none"
          viewBox="0 0 1440 64"
          aria-hidden
        >
          <path fill="#ffffffc9" d="M0 10Q250 71 540 33T1010 31T1440 8V64H0Z" />
          <path fill="var(--panel)" d="M0 24Q180 58 410 39T822 38T1160 40T1440 21V64H0Z" />
        </svg>
      </section>

      {/* 赛事阵容：三块 stat 卡 */}
      <section id="lineup" aria-labelledby="lineup-title">
        <SectionTitle id="lineup-title">赛事阵容</SectionTitle>
        <dl className="grid gap-4 sm:grid-cols-3">
          <div className="border border-line/80 bg-panel/50 px-5 py-4">
            <dt className="text-xs uppercase tracking-wider text-muted">承办方</dt>
            <dd className="mt-2 flex items-center gap-2 font-display text-lg text-ink">
              <img src={EVO_LOGO} width={30} height={30} alt="" />
              Evo
            </dd>
          </div>
          <div className="border border-line/80 bg-panel/50 px-5 py-4">
            <dt className="text-xs uppercase tracking-wider text-muted">赛事解说</dt>
            <dd className="mt-2 flex items-center gap-2 font-display text-lg text-ink">
              <Mic className="h-5 w-5 text-ember" aria-hidden />
              抖音小青年
            </dd>
          </div>
          <div className="border border-line/80 bg-panel/50 px-5 py-4">
            <dt className="text-xs uppercase tracking-wider text-muted">赞助商</dt>
            <dd className="mt-2 flex items-center gap-3">
              <img src={zd} alt="ZD 致动" className="h-5 w-auto" />
              <small className="border border-line/80 px-1.5 py-0.5 text-[11px] text-muted">待确认</small>
            </dd>
          </div>
        </dl>
      </section>

      {/* 报名须知 + 战队报名（演示） */}
      <section id="guide" aria-labelledby="guide-title">
        <SectionTitle id="guide-title">报名须知</SectionTitle>
        <div className="border border-line/80 bg-panel/50 px-5 py-4">
          <h3 className="font-display text-lg text-ink">集结队友，准备出发！</h3>
          <p className="mt-2 text-sm leading-relaxed text-muted">
            本届世界尽头杯计划招募 <b className="text-ink">{teamLimit} 支战队</b>
            。选择战队，核对出战名单，提交后就能在下方查看报名进度。
          </p>
          <small className="mt-2 block text-xs text-muted">报名时间、参赛资格与名额分配方式待公布。</small>
        </div>
      </section>

      <section id="signup" aria-labelledby="signup-title">
        <SectionTitle id="signup-title">战队报名</SectionTitle>
        <div className="border border-line/80 bg-panel/50 p-5">
          {!applied && (
            <form id="registration" ref={registration} tabIndex={-1} onSubmit={submit}>
              <fieldset>
                <legend className="mb-3 font-display text-base text-ink">
                  选择你的战队，核对出战名单
                </legend>
                <div className="grid gap-3 sm:grid-cols-2">
                  {teams.slice(0, 2).map((team) => (
                    <label
                      className="flex cursor-pointer items-center gap-3 border border-line/80 bg-panel2/50 px-4 py-3 transition-colors hover:bg-white/5 has-[:checked]:border-ember has-[:checked]:bg-ember/10"
                      key={team.tag}
                    >
                      <input type="radio" name="squad" value={team.tag} required className="sr-only" />
                      <Shield team={team} />
                      <span className="min-w-0">
                        <strong className="block font-display text-base text-ink">{team.name}</strong>
                        <span className="mt-0.5 block text-xs text-muted">
                          队长　{team.captain}
                          <br />
                          队员　{team.players.join("、")}
                        </span>
                      </span>
                    </label>
                  ))}
                </div>
              </fieldset>
              <small className="mt-3 block text-xs text-muted">仅供演示，不会发送数据或占用名额。</small>
              <button
                className="mt-4 inline-flex h-11 items-center gap-2 bg-ember px-5 font-display text-base font-bold text-[color:var(--on-accent)] transition-transform hover:-translate-y-0.5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ember/40"
                id="submit"
                type="submit"
              >
                模拟提交报名
              </button>
            </form>
          )}
          <div id="mine" tabIndex={-1} ref={mine}>
            <h3 className="font-display text-base text-ink">我的比赛</h3>
            <div id="progress" aria-live="polite" className="mt-2 border border-line/70 bg-panel2/50 px-4 py-3 text-sm text-muted">
              {applied ? applied.name + " · 模拟报名已提交，等待审核。" : "报名后可在这里查看进度。"}
            </div>
            {applied && (
              <button
                className="mt-3 inline-flex h-9 items-center border border-line/80 px-4 text-sm text-muted transition-colors hover:border-ember hover:text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ember/40"
                id="reset"
                type="button"
                onClick={() => setApplied(undefined)}
              >
                重置演示
              </button>
            )}
          </div>
        </div>
      </section>

      <Directory />

      <section id="schedule" aria-labelledby="schedule-title">
        <SectionTitle id="schedule-title">赛程安排</SectionTitle>
        <div className="border-l-2 border-ember bg-panel/50 px-5 py-4">
          <h3 className="font-display text-lg text-ink">比赛时间待公布</h3>
          <p className="mt-1 text-sm text-muted">分组名单和晋级规则将在这里公布。</p>
        </div>
      </section>
    </div>
  );
}