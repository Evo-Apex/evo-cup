import {
  ArrowLeft,
  ArrowUpRight,
  ChevronLeft,
  ChevronRight,
  Layers,
  Radar,
  Table2,
  UserRound,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";

import type { PlayerProMatch, ProCandidate, ProValues } from "@/lib/types";
import type { PlayerCardView } from "./usePlayerCard";
import styles from "./ProMatchCard.module.css";

const cities = {
  SAPPORO: { file: "sapporo", title: "CHAMPS", event: "札幌冠军赛" },
  PARIS: { file: "paris", title: "EWC", event: "巴黎 EWC" },
  "LAS VEGAS": { file: "vegas", title: "PLAYOFFS", event: "拉斯维加斯季后赛" },
};
const labels = ["局均伤害", "前五率", "局均击杀", "局均助攻", "击杀参与率"];
const trialGames = 18;
type Props = { data: Pick<PlayerCardView, "username" | "avatarUrl" | "elo">; match: PlayerProMatch };

function metric(values: ProValues, i: number) {
  return values[i].toFixed(i === 0 ? 0 : 2) + (i === 1 || i === 4 ? "%" : "");
}

function Portrait({ src }: { src?: string }) {
  const [failed, setFailed] = useState("");
  return src && failed !== src ? (
    <img src={src} draggable={false} alt="" onError={() => setFailed(src)} />
  ) : (
    <UserRound aria-hidden="true" strokeWidth={1.1} />
  );
}

function photo(pro: ProCandidate) {
  return pro.hasPortrait ? `/api/pro-cards/${pro.athlete}.webp` : undefined;
}

function ProFace({ pro, trial }: { pro: ProCandidate; trial: boolean }) {
  const city = cities[pro.city];
  const units = Array.from(pro.name).reduce(
    (n, c) => n + (/^[ilI.1]$/.test(c) ? 0.36 : /^[a-z0-9]$/.test(c) ? 0.62 : /^[A-Z]$/.test(c) ? 0.8 : 1),
    0,
  );
  return (
    <span
      className={styles.face}
      data-city={city.file}
      style={{ backgroundImage: `url(/api/pro-cards/${city.file}.webp)` }}
    >
      <span className={styles.stamp}>
        <svg viewBox="0 0 210 38" fill="currentColor" aria-hidden="true">
          <text
            x="0"
            y="36"
            fontSize="48"
            textLength={city.file === "paris" ? 108 : 210}
            lengthAdjust="spacingAndGlyphs"
          >
            {city.title}
          </text>
          {city.file === "paris" && (
            <>
              <path d="M120 36 134 1H154L140 36Z" fill="#ff5142" />
              <path d="M146 36 160 1H180L166 36ZM172 36 186 1H206L192 36Z" />
            </>
          )}
        </svg>
        <span>
          20
          <br />
          26
        </span>
      </span>
      <span className={styles.portrait}>
        <Portrait src={photo(pro)} />
      </span>
      <span className={styles.score}>
        {trial && <small>试算</small>}
        {pro.score.toFixed(1)}%
      </span>
      <span className={styles.caption}>
        <strong style={{ fontSize: `${Math.min(17, 85 / units)}cqi` }}>{pro.name}</strong>
        <span>
          {pro.tag}
          <small>{pro.city} 2026</small>
        </span>
      </span>
    </span>
  );
}

function PersonalFace({ data, match }: Props) {
  return (
    <div
      className={styles.personal}
      style={{
        backgroundImage: "linear-gradient(130deg,#def0ff80,#1c61d282),url(/api/pro-cards/sapporo.webp)",
      }}
    >
      <b>EVO CUP</b>
      <div className={styles.avatar}>
        <Portrait src={data.avatarUrl} />
      </div>
      <div className={styles.personalStats}>
        <div>
          <strong title={data.username}>{data.username}</strong>
          <b>{match.games} 局</b>
        </div>
        <dl>
          {[0, 2, 3, 1, 4, 5].map((i) => (
            <div key={i}>
              <dt>{labels[i] ?? "ELO"}</dt>
              <dd>{i === 5 ? data.elo.scoreText : metric(match.values, i)}</dd>
            </div>
          ))}
        </dl>
      </div>
    </div>
  );
}

function point(i: number, fraction: number) {
  const angle = (i * 2 * Math.PI) / labels.length;
  return [190 + 105 * Math.sin(angle) * fraction, 145 - 105 * Math.cos(angle) * fraction];
}

function shape(values: number[] | number) {
  return labels.map((_, i) => point(i, typeof values === "number" ? values : values[i]).join(",")).join(" ");
}

function MatchChart({ pro }: { pro: ProCandidate }) {
  return (
    <svg
      className={styles.chart}
      viewBox="0 0 380 284"
      role="img"
      aria-label="五项指标的赛事内分位，实线为本站选手，虚线为职业选手。切换至数据对比查看数值。"
    >
      {[0.2, 0.4, 0.6, 0.8, 1].map((v) => (
        <polygon key={v} points={shape(v)} stroke="#ffffff35" fill="#ffffff04" />
      ))}
      {labels.map((label, i) => (
        <path key={label} d={`M190,145 L${point(i, 1)}`} stroke="#ffffff30" />
      ))}
      <polygon
        points={shape(pro.percentiles)}
        fill="#ffb34a25"
        stroke="#ffc269"
        strokeWidth="2.5"
        strokeDasharray="5 3"
      />
      <polygon points={shape(pro.yours)} fill="#42dbff30" stroke="#53e2ff" strokeWidth="2.5" />
      {labels.map((label, i) => (
        <g key={label}>
          <circle cx={point(i, pro.yours[i])[0]} cy={point(i, pro.yours[i])[1]} r="3.4" fill="#92f2ff" />
          <text
            x={point(i, 1.43)[0]}
            y={point(i, i === 0 ? 1.22 : 1.28)[1] + 5}
            textAnchor="middle"
            fill="white"
            fontSize="14"
          >
            {label}
          </text>
        </g>
      ))}
    </svg>
  );
}

function Comparison({ data, match, close }: Props & { close: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [selected, setSelected] = useState(0);
  const [numbers, setNumbers] = useState(false);
  const { candidates, games, values } = match;
  const pro = candidates[selected] ?? candidates[0];
  const city = cities[pro.city];
  const gaps = pro.yours.map((value, i) => Math.abs(value - pro.percentiles[i]));
  const nearest = gaps.indexOf(Math.min(...gaps));

  useEffect(() => {
    const el = dialog.current!;
    el.showModal();
    return () => el.close();
  }, []);

  function select(i: number) {
    const next = (i + candidates.length) % candidates.length;
    setSelected(next);
    const bar = dialog.current?.querySelector("nav");
    const item = bar?.children[next] as HTMLElement | undefined;
    if (bar && item) bar.scrollLeft = item.offsetLeft - (bar.clientWidth - item.clientWidth) / 2;
  }

  return createPortal(
    <dialog
      ref={dialog}
      className={styles.dialog}
      aria-label="职业模板对比"
      onCancel={(e) => {
        e.preventDefault();
        close();
      }}
      onKeyDown={(e) => {
        // 外层选手资料也监听 Escape，内层先单独关闭。
        e.stopPropagation();
        if (e.key === "Escape") {
          e.preventDefault();
          close();
        }
        if (e.key === "ArrowRight") select(selected + 1);
        if (e.key === "ArrowLeft") select(selected - 1);
      }}
    >
      <div
        className={styles.scene}
        style={{
          backgroundImage: `linear-gradient(100deg,#041021f7,#061026d9),url(/api/pro-cards/${city.file}.webp)`,
        }}
      >
        <div className={styles.toolbar}>
          <button type="button" onClick={close}>
            <ArrowLeft />
            返回选手资料
          </button>
          <div>
            <button type="button" aria-pressed={!numbers} onClick={() => setNumbers(false)}>
              <Radar />
              雷达图
            </button>
            <button type="button" aria-pressed={numbers} onClick={() => setNumbers(true)}>
              <Table2 />
              数据对比
            </button>
          </div>
        </div>
        <div className={styles.versus}>
          <div className={styles.player}>
            <PersonalFace data={data} match={match} />
            <p>
              <b>{data.username}</b> {games} 局
            </p>
          </div>
          <section className={styles.analysis} aria-live="polite">
            <h2>
              {games < trialGames ? "试算相似度" : "打法相似度"} <strong>{pro.score.toFixed(1)}%</strong>
            </h2>
            {numbers ? (
              <table className={styles.chart}>
                <thead>
                  <tr>
                    <th title={data.username}>{data.username}</th>
                    <th>指标</th>
                    <th>{pro.name}</th>
                  </tr>
                </thead>
                <tbody>
                  {labels.map((label, i) => (
                    <tr key={label} className={i === nearest ? styles.closest : undefined}>
                      <td>{metric(values, i)}</td>
                      <th scope="row">{label}</th>
                      <td>{metric(pro.values, i)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            ) : (
              <MatchChart pro={pro} />
            )}
            <p>最接近 · {labels[nearest]}</p>
            <div>
              {metric(values, nearest)}　/　{metric(pro.values, nearest)}
            </div>
            <small>
              {games < trialGames && "不足 18 局，仅供参考。"}按 2026 {city.event} 选手的分位比较，五项各占
              20%。
            </small>
          </section>
          <div className={styles.player}>
            <ProFace pro={pro} trial={games < trialGames} />
            <p>
              <b>{pro.name}</b> {pro.games} 局
            </p>
          </div>
        </div>
        <div className={styles.ranking}>
          <div>
            <Layers />
            相似选手 <span>TOP {candidates.length}</span>
            <hr />
            <button type="button" aria-label="上一位选手" onClick={() => select(selected - 1)}>
              <ChevronLeft />
            </button>
            <button type="button" aria-label="下一位选手" onClick={() => select(selected + 1)}>
              <ChevronRight />
            </button>
          </div>
          <nav aria-label="相似选手">
            {candidates.map((item, i) => (
              <button
                type="button"
                key={item.athlete}
                aria-pressed={item.athlete === pro.athlete}
                onClick={() => select(i)}
              >
                <Portrait src={photo(item)} />
                <span>
                  {item.name}
                  <strong>{item.score.toFixed(1)}%</strong>
                </span>
              </button>
            ))}
          </nav>
        </div>
      </div>
    </dialog>,
    document.body,
  );
}

export function ProMatchCard({ data, match }: Props) {
  const [open, setOpen] = useState(false);
  const top = match.candidates[0];
  return (
    <>
      <button
        type="button"
        className={styles.mini}
        aria-haspopup="dialog"
        onClick={() => setOpen(true)}
        aria-label={`展开职业模板对比，${top.name}，${match.games < trialGames ? "试算" : ""}相似度 ${top.score.toFixed(1)}%`}
      >
        <ProFace pro={top} trial={match.games < trialGames} />
        <span>
          职业模板 <ArrowUpRight size={15} />
        </span>
      </button>
      {open && <Comparison data={data} match={match} close={() => setOpen(false)} />}
    </>
  );
}
