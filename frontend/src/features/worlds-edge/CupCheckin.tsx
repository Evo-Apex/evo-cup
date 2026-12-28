import { useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";

import { api } from "@/lib/api";
import cupLogo from "./assets/logo.webp";
import exampleRank from "./assets/example-rank.png";
import exampleHistory from "./assets/example-history.png";
import { CupCheckinSubmissionsPanel } from "./CupCheckinSubmissions";

/**
 * 世界尽头杯 · 队长收集页（波 P126，P126.3 独立单页重做）
 *
 * 公开路径 /cup-checkin——浮在 AppShell 外的独立单页,自带身份头。
 * 队长一次填全:账号 / 战队信息 / 队员分配(每人账号+头像) / 图片证明。
 * 落 cup_entries source=form,走 P119 既有开通链。同队标重交 = 覆盖。
 */

interface CheckinMember {
  username: string;
  nick: string;
  contact: string;
  avatarUrl: string;
  rankShotUrl: string;
  histRankUrl: string;
}

interface ImageSlotState {
  url: string;
  thumb?: string;
}

interface CheckinResult {
  id: string;
  teamName: string;
  teamTag: string;
  captainNick: string;
  status: string;
}

async function uploadCheckinImage(kind: string, file: File): Promise<ImageSlotState> {
  const fd = new FormData();
  fd.append("file", file);
  const r = await fetch(`/api/cup/checkin/upload?kind=${kind}`, { method: "POST", body: fd });
  const j = (await r.json()) as { data?: { url?: string; thumbUrl?: string }; error?: { message?: string } };
  if (!r.ok || !j.data?.url) throw new Error(j.error?.message ?? "上传失败");
  return { url: j.data.url, thumb: j.data.thumbUrl || j.data.url };
}

/* ---------- 基础件 ---------- */

const inputCls =
  "h-10 w-full rounded-lg border border-[#c8d8f0] bg-white px-3 text-sm text-[#1a2b4a] outline-none placeholder:text-[#9ab0d0] focus:border-[#3b82f6]";
const labelCls = "mb-1 block text-xs font-bold text-[#3d5578]";

function Field({ label, hint, children }: { label: string; hint?: string; children: React.ReactNode }) {
  return (
    <div>
      <label className={labelCls}>
        {label}
        {hint && <span className="ml-2 font-normal text-[#8aa0c0]">{hint}</span>}
      </label>
      {children}
    </div>
  );
}

function Section({ no, title, sub, children }: { no: string; title: string; sub?: string; children: React.ReactNode }) {
  return (
    <section className="rounded-xl border border-[#d8e4f8] bg-white p-5 shadow-[0_6px_24px_rgba(20,50,110,0.07)]">
      <div className="mb-4 flex items-baseline gap-2">
        <span className="flex h-6 w-6 items-center justify-center rounded-md bg-[#3b82f6] text-xs font-black text-white">{no}</span>
        <h2 className="text-sm font-black text-[#1a2b4a]">{title}</h2>
        {sub && <span className="text-xs text-[#8aa0c0]">{sub}</span>}
      </div>
      {children}
    </section>
  );
}

function ImageSlot({
  kind,
  label,
  hint,
  example,
  square,
  value,
  busy,
  onPick,
  onClear,
  size = "wide",
}: {
  kind: string;
  label: string;
  hint?: string;
  example?: string;
  square?: boolean;
  value: ImageSlotState | null;
  busy: boolean;
  onPick: (f: File) => void;
  onClear: () => void;
  size?: "wide" | "mini";
}) {
  return (
    <div>
      <span className="mb-1 flex items-center gap-2 text-xs font-bold text-[#3d5578]">
        {label}
        {hint && <span className="font-normal text-[#8aa0c0]">{hint}</span>}
        {example && (
          <a href={example} target="_blank" rel="noreferrer" className="group ml-auto flex items-center gap-1 font-normal text-[#3b82f6]">
            <img src={example} alt="示例" className={`rounded border border-[#c8d8f0] object-cover ${size === "mini" ? "h-5 w-9" : "h-6 w-11"}`} />
            示例
          </a>
        )}
      </span>
      <label
        className={`relative flex cursor-pointer items-center justify-center overflow-hidden rounded-lg border border-dashed border-[#c8d8f0] bg-[#f8fbff] text-center transition hover:border-[#3b82f6] ${
          square ? "aspect-square" : size === "mini" ? "h-[72px]" : "aspect-[16/9]"
        }`}
      >
        <input
          type="file"
          accept="image/png,image/jpeg,image/webp"
          className="hidden"
          onChange={(e) => {
            const f = e.target.files?.[0];
            if (f) onPick(f);
            e.target.value = "";
          }}
        />
        {value ? (
          <>
            <img src={value.thumb} alt={label} className="h-full w-full object-cover" />
            <button
              type="button"
              className="absolute right-1 top-1 rounded-md bg-[#1a2b4a]/80 px-1.5 py-0.5 text-[10px] text-white"
              onClick={(e) => {
                e.preventDefault();
                onClear();
              }}
            >
              移除
            </button>
          </>
        ) : (
          <span className="px-2 text-xs text-[#8aa0c0]">{busy ? "上传中…" : "+ 选填图片"}</span>
        )}
      </label>
    </div>
  );
}

function StandaloneFrame({
  children,
  sub,
  tab,
  onTab,
}: {
  children: React.ReactNode;
  sub: string;
  tab?: Tab;
  onTab?: (t: Tab) => void;
}) {
  return (
    <div className="min-h-screen bg-[#0a1424]">
      <header className="border-b border-white/10 bg-[#0d1830]">
        <div className="mx-auto flex max-w-[1200px] items-center gap-3 px-5 py-3">
          <img src={cupLogo} alt="EVO CUP" className="h-9 w-auto" />
          <span className="ml-1 hidden border-l border-white/15 pl-3 text-[11px] tracking-wide text-[#7d93b5] sm:inline">{sub}</span>
          {tab && onTab && (
            <nav className="ml-auto flex items-center gap-1">
              {(
                [
                  { id: "form", label: "填写提交" },
                  { id: "lookup", label: "提交查询" },
                ] as { id: Tab; label: string }[]
              ).map((t) => (
                <button
                  key={t.id}
                  className={`rounded-lg px-4 py-1.5 text-sm font-bold transition ${
                    tab === t.id ? "bg-[#3b82f6] text-white" : "text-[#7d93b5] hover:bg-white/10 hover:text-white"
                  }`}
                  onClick={() => onTab(t.id)}
                >
                  {t.label}
                </button>
              ))}
            </nav>
          )}
        </div>
      </header>
      {children}
    </div>
  );
}

/* ---------- 页面 ---------- */

type Tab = "form" | "lookup";

export default function CupCheckin({ initialTab = "form" }: { initialTab?: Tab }) {
  const [tab, setTab] = useState<Tab>(initialTab);
  const [username, setUsername] = useState("");
  const [nick, setNick] = useState("");
  const [contact, setContact] = useState("");
  const [teamName, setTeamName] = useState("");
  const [tag, setTag] = useState("");
  const [members, setMembers] = useState<CheckinMember[]>([{ username: "", nick: "", contact: "", avatarUrl: "", rankShotUrl: "", histRankUrl: "" }]);
  const [images, setImages] = useState<Record<string, ImageSlotState | null>>({});
  const [uploading, setUploading] = useState<string | null>(null);
  const [uploadError, setUploadError] = useState("");
  const uploadSeq = useRef(0);

  const pickImage = async (kind: string, file: File) => {
    setUploading(kind);
    setUploadError("");
    try {
      const v = await uploadCheckinImage(kind, file);
      setImages((prev) => ({ ...prev, [kind]: v }));
    } catch (e) {
      setUploadError(e instanceof Error ? e.message : "上传失败");
    } finally {
      setUploading(null);
    }
  };

  const MEMBER_FIELD_KIND: Record<string, string> = { avatarUrl: "avatar", rankShotUrl: "rank-proof", histRankUrl: "history-rank" };
  const pickMemberImage = async (idx: number, field: "avatarUrl" | "rankShotUrl" | "histRankUrl", file: File) => {
    const kind = `member-${idx}-${field}-${(uploadSeq.current += 1)}`;
    setUploading(kind);
    setUploadError("");
    try {
      const v = await uploadCheckinImage(MEMBER_FIELD_KIND[field], file);
      setMembers((prev) => prev.map((m, j) => (j === idx ? { ...m, [field]: v.url } : m)));
    } catch (e) {
      setUploadError(e instanceof Error ? e.message : "上传失败");
    } finally {
      setUploading(null);
    }
  };

  const mut = useMutation({
    mutationFn: () =>
      api.post<CheckinResult>("/cup/checkin", {
        captainUsername: username,
        captainNick: nick,
        captainContact: contact,
        teamName,
        teamTag: tag,
        members: members.filter((m) => m.nick.trim() !== ""),
        avatarUrl: images.avatar?.url ?? "",
        rankShotUrl: images["rank-proof"]?.url ?? "",
        historyRankShotUrl: images["history-rank"]?.url ?? "",
        teamLogoUrl: images["team-logo"]?.url ?? "",
      }),
  });

  const result = mut.data;
  const errText = uploadError || (mut.error && typeof mut.error === "object" && "message" in mut.error ? String((mut.error as { message: string }).message) : "");

  if (result) {
    return (
      <StandaloneFrame sub="世界尽头杯 · 战队报名" tab={tab} onTab={setTab}>
        <div className="mx-auto w-full max-w-[640px] px-4 py-16">
          <div className="rounded-2xl border border-[#d8e4f8] bg-white p-8 text-center shadow-[0_8px_30px_rgba(59,130,246,0.08)]">
            <div className="text-4xl">✅</div>
            <h1 className="mt-3 text-2xl font-black text-[#1a2b4a]">报名已提交</h1>
            <p className="mt-2 text-sm text-[#5a7295]">
              {result.teamName}（{result.teamTag}）已进赛事组名单池。
            </p>
            <div className="mx-auto mt-6 max-w-[380px] rounded-xl bg-[#f2f7ff] p-4 text-left text-sm text-[#3d5578]">
              <p>· 队长：{result.captainNick}</p>
              <p>· 状态：已收集，等赛事组开通</p>
              <p>· 查账号：切到「提交查询」页输队标 {result.teamTag} 查账号密码</p>
              <p>· 改名单：回本页用同一个队标重新提交即可覆盖</p>
            </div>
            <button
              className="mt-6 rounded-lg border border-[#c8d8f0] bg-white px-5 py-2 text-sm font-bold text-[#3d5578] hover:border-[#3b82f6]"
              onClick={() => {
                setImages({});
                mut.reset();
              }}
            >
              再填一份
            </button>
          </div>
        </div>
      </StandaloneFrame>
    );
  }

  if (tab === "lookup") {
    return (
      <StandaloneFrame sub="世界尽头杯 · 战队报名" tab={tab} onTab={setTab}>
        <CupCheckinSubmissionsPanel />
      </StandaloneFrame>
    );
  }

  return (
    <StandaloneFrame sub="世界尽头杯 · 战队报名" tab={tab} onTab={setTab}>
      <div className="mx-auto w-full max-w-[1200px] px-4 py-8 sm:px-6 sm:py-10">
        {/* Hero */}
        <div className="mb-8 flex flex-wrap items-end justify-between gap-3">
          <div>
            <h1 className="text-3xl font-black tracking-wide text-white sm:text-4xl">
              世界尽头杯 · <span className="text-[#5b9bff]">战队报名</span>
            </h1>
            <p className="mt-2 text-sm text-[#7d93b5]">队长填写一次,全队进名单。账号 · 战队 · 队员 · 图片证明,一屏交完。</p>
          </div>
          <p className="text-xs text-[#5a7295]">同队标重复提交 = 覆盖更新 · 已开通改名单找赛事组</p>
        </div>

        {/* 主体 12 栏 */}
        <div className="grid gap-5 lg:grid-cols-12">
          {/* 左列：账号 + 战队 + 队长图证 */}
          <div className="space-y-5 lg:col-span-5">
            <Section no="①" title="我的账号" sub="队长本人">
              <div className="grid gap-4 sm:grid-cols-2">
                <Field label="登录账号" hint="3-24 位字母/数字/下划线">
                  <input className={inputCls} value={username} onChange={(e) => setUsername(e.target.value)} placeholder="如 dawnsg_cap" />
                </Field>
                <Field label="名称" hint="游戏内昵称">
                  <input className={inputCls} value={nick} onChange={(e) => setNick(e.target.value)} placeholder="如 曙光队长" />
                </Field>
                <div className="sm:col-span-2">
                  <Field label="联系方式" hint="QQ / Overstat，选填">
                    <input className={inputCls} value={contact} onChange={(e) => setContact(e.target.value)} placeholder="选填" />
                  </Field>
                </div>
              </div>
            </Section>

            <Section no="②" title="战队信息">
              <div className="grid gap-4 sm:grid-cols-2">
                <Field label="战队名称" hint="2-48 字">
                  <input className={inputCls} value={teamName} onChange={(e) => setTeamName(e.target.value)} placeholder="如 曙光列车" />
                </Field>
                <Field label="战队缩写" hint="1-8 位字母/数字，记分表用">
                  <input className={inputCls} value={tag} onChange={(e) => setTag(e.target.value.toUpperCase())} placeholder="如 SG" maxLength={8} />
                </Field>
              </div>
            </Section>

            <Section no="③" title="队长图片证明" sub="全部选填 · JPG/PNG/WebP ≤2MB">
              <div className="grid grid-cols-2 gap-3">
                <ImageSlot kind="avatar" label="头像" hint="1:1" square value={images.avatar ?? null} busy={uploading === "avatar"}
                  onPick={(f) => void pickImage("avatar", f)} onClear={() => setImages((p) => ({ ...p, avatar: null }))} />
                <ImageSlot kind="team-logo" label="战队图标" hint="队徽" square value={images["team-logo"] ?? null} busy={uploading === "team-logo"}
                  onPick={(f) => void pickImage("team-logo", f)} onClear={() => setImages((p) => ({ ...p, "team-logo": null }))} />
                <div className="col-span-2">
                  <ImageSlot kind="rank-proof" label="排位数据" hint="当前段位截图" example={exampleRank}
                    value={images["rank-proof"] ?? null} busy={uploading === "rank-proof"}
                    onPick={(f) => void pickImage("rank-proof", f)} onClear={() => setImages((p) => ({ ...p, "rank-proof": null }))} />
                </div>
                <div className="col-span-2">
                  <ImageSlot kind="history-rank" label="历史段位" hint="段位勋章页截图" example={exampleHistory}
                    value={images["history-rank"] ?? null} busy={uploading === "history-rank"}
                    onPick={(f) => void pickImage("history-rank", f)} onClear={() => setImages((p) => ({ ...p, "history-rank": null }))} />
                </div>
              </div>
              <div className="mt-3 rounded-lg bg-[#f2f7ff] px-4 py-3 text-xs leading-5 text-[#5a7295]">
                <p className="mb-1 font-bold text-[#3d5578]">图片声明</p>
                <p>
                  ① 图片仅用于赛事组核对身份与段位、以及杯赛页面展示（战队页 / 排行榜 / 队伍详情）；② 均为自愿提供，不传不影响报名有效性；
                  ③ 提交即视为同意赛事组在站内展示，可随时联系赛事组删除或替换；④ 排位截图需为本账号当前赛季真实段位，历史段位需为本人勋章页——赛事组保留抽查权。
                </p>
              </div>
            </Section>
          </div>

          {/* 右列：队员分配 */}
          <div className="lg:col-span-7">
            <Section no="④" title="队员分配" sub="每人一行 · 账号 + 昵称 + 头像 · 最多 6 人">
              <p className="mb-4 text-xs text-[#8aa0c0]">
                队长自动占 1 号位（账号在左侧①）。空行提交时自动忽略；账号撞名时开通退回随机账号。
              </p>
              <div className="space-y-3">
                {members.map((m, i) => (
                  <div key={i} className="rounded-lg border border-[#e3ecfa] bg-[#f8fbff] p-3">
                    <div className="mb-2 flex items-center gap-2">
                      <span className="flex h-5 w-5 items-center justify-center rounded bg-[#dbe8fb] text-[10px] font-black text-[#3b6fc4]">{i + 2}</span>
                      <span className="text-xs font-bold text-[#3d5578]">队员 {i + 2} 号位</span>
                      {members.length > 1 && (
                        <button
                          className="ml-auto rounded-md px-2 py-0.5 text-xs text-[#8aa0c0] hover:bg-white hover:text-[#e05252]"
                          onClick={() => setMembers((prev) => prev.filter((_, j) => j !== i))}
                        >
                          删除
                        </button>
                      )}
                    </div>
                    <div className="flex gap-3">
                      <div className="grid flex-1 gap-2 sm:grid-cols-3">
                        <Field label="登录账号" hint="选填">
                          <input className={inputCls} value={m.username}
                            onChange={(e) => setMembers((prev) => prev.map((x, j) => (j === i ? { ...x, username: e.target.value.toLowerCase() } : x)))}
                            placeholder="如 sg_m1" />
                        </Field>
                        <Field label="昵称">
                          <input className={inputCls} value={m.nick}
                            onChange={(e) => setMembers((prev) => prev.map((x, j) => (j === i ? { ...x, nick: e.target.value } : x)))}
                            placeholder="游戏昵称" />
                        </Field>
                        <Field label="联系方式" hint="选填">
                          <input className={inputCls} value={m.contact}
                            onChange={(e) => setMembers((prev) => prev.map((x, j) => (j === i ? { ...x, contact: e.target.value } : x)))}
                            placeholder="QQ / Overstat" />
                        </Field>
                      </div>
                      <div className="flex shrink-0 gap-2">
                        {([
                          { field: "avatarUrl", label: "头像", square: true },
                          { field: "rankShotUrl", label: "排位", square: false },
                          { field: "histRankUrl", label: "历史段位", square: false },
                        ] as { field: "avatarUrl" | "rankShotUrl" | "histRankUrl"; label: string; square: boolean }[]).map((slot) => (
                          <div key={slot.field} className={slot.square ? "w-[72px]" : "w-[110px]"}>
                            <span className="mb-1 block text-xs font-bold text-[#3d5578]">{slot.label}</span>
                            <ImageSlot kind={`member-${i}-${slot.field}`} label="" size="mini"
                              value={m[slot.field] ? { url: m[slot.field], thumb: m[slot.field] } : null}
                              busy={(uploading ?? "").startsWith(`member-${i}-${slot.field}-`)}
                              onPick={(f) => void pickMemberImage(i, slot.field, f)}
                              onClear={() => setMembers((prev) => prev.map((x, j) => (j === i ? { ...x, [slot.field]: "" } : x)))} />
                          </div>
                        ))}
                      </div>
                    </div>
                  </div>
                ))}
              </div>
              {members.length < 6 && (
                <button
                  className="mt-3 w-full rounded-lg border border-dashed border-[#c8d8f0] px-3 py-2 text-xs font-bold text-[#3b82f6] hover:border-[#3b82f6]"
                  onClick={() => setMembers((prev) => [...prev, { username: "", nick: "", contact: "", avatarUrl: "", rankShotUrl: "", histRankUrl: "" }])}
                >
                  + 加一名队员（自动多一个头像位）
                </button>
              )}
            </Section>
          </div>
        </div>

        {/* 提交条 */}
        <div className="mt-6 grid gap-3 lg:grid-cols-[1fr_auto]">
          {errText && (
            <div className="rounded-lg border border-[#f0c8c8] bg-[#fff5f5] px-4 py-2.5 text-sm text-[#c04545] lg:order-2">{errText}</div>
          )}
          <button
            className="h-12 rounded-xl bg-[#3b82f6] text-base font-black text-white shadow-[0_4px_18px_rgba(59,130,246,0.4)] hover:bg-[#2f6fe0] disabled:opacity-50"
            disabled={mut.isPending || !username.trim() || !nick.trim() || !teamName.trim() || !tag.trim()}
            onClick={() => mut.mutate()}
          >
            {mut.isPending ? "提交中…" : "提交报名"}
          </button>
          <div className="hidden lg:block" />
        </div>
        <p className="mt-3 text-center text-xs text-[#5a7295]">
          开通完成后到顶部「提交查询」页输队标查账号密码。
        </p>
      </div>
    </StandaloneFrame>
  );
}