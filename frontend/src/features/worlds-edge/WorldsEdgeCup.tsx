import { useLayoutEffect, useRef, useState, type FormEvent } from "react";
import { Flag, ChevronsDown, Mic, Search } from "lucide-react";
import { Seo } from "@/components/Seo";
import { EVO_LOGO } from "@/lib/skinIcon";
import { cupTitle, teamLimit } from "./event";
import { CupPlayerPanels } from "./CupPanels";
import { useAuthStore } from "@/store/auth";
import logo from "./assets/logo.webp";
import zd from "./assets/zd-mark.svg";
import "./page.css";

// 波 P118.3 起住进 AppShell 站内壳（导航 / 页脚 / 主题都是站点的）。
// 演示开关：dev server 恒开；本机构建走 compose dev overlay 传
// VITE_CUP_DEMO=1；GHCR 线上构建不带这个参数 → 无演示数据，名单与
// 赛程留给真数据接入。
const CUP_DEMO = import.meta.env.DEV || import.meta.env.VITE_CUP_DEMO === "1";

// 示例名单：报名状态只保存在当前页面，不写入账号或赛事接口。
const demoTeams = [
  { tag: "FF", name: "霜火小队", captain: "小雪", players: ["青柠", "阿洛"], color: "#1c61d7" },
  { tag: "MO", name: "橘子汽水", captain: "橙子", players: ["柚子", "乌龙"], color: "#c45313" },
  { tag: "PG", name: "企鹅冲锋队", captain: "冰块", players: ["团子", "阿白"], color: "#097866" },
  { tag: "SN", name: "雪线之上", captain: "松露", players: ["谷雨", "三七"], color: "#6652c7" },
  { tag: "SK", name: "晴空万里", captain: "风铃", players: ["阿飞", "北岛"], color: "#0d79b5" },
  { tag: "ST", name: "星轨列车", captain: "布丁", players: ["洛洛", "蓝莓"], color: "#b2376d" },
];
type Team = (typeof demoTeams)[number];
const teams: Team[] = CUP_DEMO ? demoTeams : [];

function Roster({ team }: { team: Team }) {
  return (
    <>
      <span className="team-shield" style={{ backgroundColor: team.color }}>
        {team.tag}
      </span>
      <strong>{team.name}</strong>
      <span className="players">
        <span>队长　{team.captain}</span>
        <span>队员　{team.players.join("、")}</span>
      </span>
    </>
  );
}

function Heading({ children }: { children: string }) {
  return (
    <h2 className="heading">
      <i />
      {children}
      <i />
    </h2>
  );
}

function Directory() {
  const [keyword, setKeyword] = useState("");
  const query = keyword.trim().toLowerCase();
  const matches = teams.filter((t) =>
    [t.name, t.tag, t.captain, ...t.players].some((value) => value.toLowerCase().includes(query)),
  );
  return (
    <section id="teams">
      <Heading>参赛战队</Heading>
      <div className="paper">
        <div className="listtop">
          <b aria-live="polite">
            {query ? "搜索结果" : CUP_DEMO ? "示例名单" : "参赛名单"} · {matches.length} 支战队
          </b>
          <label className="search">
            <Search aria-hidden />
            <input
              aria-label="搜索战队或选手"
              type="search"
              placeholder="搜索战队或选手"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
            />
          </label>
        </div>
        <div className="teamlist">
          {matches.map((team) => (
            <div className="team" key={team.tag}>
              <Roster team={team} />
            </div>
          ))}
          {!matches.length && (
            <p>{teams.length ? "没有匹配的战队，试试其他关键词。" : "参赛名单即将公布。"}</p>
          )}
        </div>
      </div>
    </section>
  );
}

export default function WorldsEdgeCup() {
  const [applied, setApplied] = useState<Team>();
  const user = useAuthStore((s) => s.user);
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
    <div className="worlds-edge">
      <Seo title={cupTitle} description="世界尽头电竞俱乐部 × Evo · 世界尽头杯视觉提案" noIndex />
      <section id="home">
          <div className="hero">
            <div className="intro">
              <div className="eyebrow">
                <i />
                世界尽头电竞俱乐部 <b>×</b> Evo
                <i />
              </div>
              <h1>
                <img src={logo} alt={cupTitle} />
              </h1>
              <div className="slogan">
                <strong>{teamLimit}</strong> 支战队，向世界尽头出发！
              </div>
              <div className="actions">
                <button
                  type="button"
                  className="btn gold"
                  id="participate"
                  onClick={() => (applied ? mine : registration).current?.scrollIntoView({ block: "center" })}
                >
                  <Flag aria-hidden />
                  <span>{applied ? "查看进度" : "立即报名"}</span>
                  <ChevronsDown aria-hidden />
                </button>
              </div>
            </div>
            <svg className="drift" preserveAspectRatio="none" viewBox="0 0 1440 64" aria-hidden>
              <path fill="#ffffffc9" d="M0 10Q250 71 540 33T1010 31T1440 8V64H0Z" />
              <path fill="#f1faff" d="M0 24Q180 58 410 39T822 38T1160 40T1440 21V64H0Z" />
            </svg>
          </div>
        </section>
      <div className="wrap">
          <section id="lineup">
            <Heading>赛事阵容</Heading>
            <dl className="credits">
              <div>
                <dt>承办方</dt>
                <dd>
                  <img src={EVO_LOGO} width={30} height={30} alt="" />
                  Evo
                </dd>
              </div>
              <div>
                <dt>赛事解说</dt>
                <dd>
                  <Mic aria-hidden />
                  抖音小青年
                </dd>
              </div>
              <div>
                <dt>赞助商</dt>
                <dd className="sponsors">
                  <span>
                    <img src={zd} alt="ZD 致动" width={1620} height={402} />
                    <small>待确认</small>
                  </span>
                </dd>
              </div>
            </dl>
          </section>
          <section id="guide">
            <Heading>报名须知</Heading>
            <div className="paper note">
              <i className="sticker" />
              <div>
                <h3>集结队友，准备出发！</h3>
                <p>
                  本届世界尽头杯计划招募 <b>{teamLimit} 支战队</b>
                  。选择战队，核对出战名单，提交后就能在下方查看报名进度。
                </p>
                <small>报名时间、参赛资格与名额分配方式待公布。</small>
              </div>
            </div>
          </section>
          <section id="signup">
            <Heading>战队报名</Heading>
            {/* 波 P119：登录玩家看真板块（资料/战队/反馈/队长报名）；
                没登录（或演示）回到原来的模拟报名块。 */}
            {user ? (
              <CupPlayerPanels />
            ) : (
            <div className="paper">
              {CUP_DEMO && !applied && (
                <form id="registration" ref={registration} tabIndex={-1} onSubmit={submit}>
                  <fieldset>
                    <legend>选择你的战队，核对出战名单</legend>
                    {teams.slice(0, 2).map((team) => (
                      <label className="team" key={team.tag}>
                        <input type="radio" name="squad" value={team.tag} required />
                        <Roster team={team} />
                      </label>
                    ))}
                  </fieldset>
                  <small>仅供演示，不会发送数据或占用名额。</small>
                  <button className="btn gold" id="submit" type="submit">
                    模拟提交报名
                  </button>
                </form>
              )}
              <div id="mine" tabIndex={-1} ref={mine}>
                <i className="sticker dino" />
                <div>
                  <h3>我的比赛</h3>
                  <div id="progress" aria-live="polite">
                    {applied ? applied.name + " · 模拟报名已提交，等待审核。" : "报名后可在这里查看进度。"}
                  </div>
                </div>
                {applied && (
                  <button
                    className="btn light"
                    id="reset"
                    type="button"
                    onClick={() => setApplied(undefined)}
                  >
                    重置演示
                  </button>
                )}
              </div>
            </div>
            )}
          </section>
          <Directory />
          <section id="schedule">
            <Heading>赛程安排</Heading>
            <div className="paper note">
              <i className="sticker cup" />
              <div>
                <h3>比赛时间待公布</h3>
                <p>分组名单和晋级规则将在这里公布。</p>
              </div>
            </div>
          </section>
        </div>

        {/* 波 P118.6：底边衔接——不用波浪（压在页脚上三条顶边各起伏，怪）。
            就是天空背景往下延一段，留出留白，然后干净切进页脚。
            留白由 .worlds-edge 的 padding-bottom 给。 */}
    </div>
  );
}
