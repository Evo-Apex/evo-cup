import { useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";

import { api } from "@/lib/api";
import cupLogo from "./assets/logo.webp";
import exampleRank from "./assets/example-rank.png";
import exampleHistory from "./assets/example-history.png";
import { CupCheckinSubmissionsPanel } from "./CupCheckinSubmissions";
import { CupLightbox, useCupLightbox } from "./CupLightbox";

/**
 * 世界尽头杯 · 队长收集页（波 P126，P126.5 主题重做）
 *
 * 独立单页双 tab：填写提交 / 提交查询。现代 web 规范取
 * modern-web-guidance（css-layout + forms）：label 显式关联、
 * <form> 语义 + type=submit、blur 校验 submit 兜底、48px 触控、
 * flex-wrap:balance 药丸、aspect-ratio 防抖、页内 lightbox 不开新页。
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
  "h-11 w-full rounded-xl border border-[#c9daf5] bg-white px-3 text-sm text-[#1a2b4a] outline-none transition placeholder:text-[#9ab0d0] focus:border-[#3b82f6] focus:ring-2 focus:ring-[#3b82f6]/20 [font-size:max(1rem,1em)]";
const labelCls = "mb-1 block text-xs font-bold text-[#3d5578]";

function Field({ label, hint, children }: { label: string; hint?: string; children: React.ReactNode }) {
  return (
    <label className="block min-w-0">
      <span className={labelCls}>
        {label}
        {hint && <span className="ml-1.5 font-normal text-[#8aa0c0]">{hint}</span>}
      </span>
      {children}
    </label>
  );
}

function Section({ no, title, sub, children }: { no: string; title: string; sub?: string; children: React.ReactNode }) {
  return (
    <section className="rounded-2xl border border-[#dfe9fb] bg-white p-4 shadow-[0_4px_18px_rgba(59,130,246,0.06)]">
      <div className="mb-3 flex items-baseline gap-2">
        <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-gradient-to-br from-[#3b82f6] to-[#7cb3ff] text-xs font-black text-white shadow-sm">
          {no}
        </span>
        <h2 className="text-sm font-black text-[#1a2b4a]">{title}</h2>
        {sub && <span className="text-[11px] text-[#8aa0c0]">{sub}</span>}
      </div>
      {children}
    </section>
  );
}

function ImageSlot({
  label,
  hint,
  example,
  square,
  value,
  busy,
  onPick,
  onClear,
  onView,
  size = "wide",
}: {
  label: string;
  hint?: string;
  example?: string;
  square?: boolean;
  value: ImageSlotState | null;
  busy: boolean;
  onPick: (f: File) => void;
  onClear: () => void;
  onView?: (url: string) => void;
  size?: "wide" | "mini";
}) {
  return (
    <div className="min-w-0">
      {(label || example) && (
        <span className="mb-1 flex items-center gap-1.5 text-xs font-bold text-[#3d5578]">
          {label}
          {hint && <span className="truncate font-normal text-[#8aa0c0]">{hint}</span>}
          {example && (
            <button
              type="button"
              className="ml-auto flex items-center gap-1 rounded-md border border-[#c9daf5] bg-white p-0.5 transition hover:ring-2 hover:ring-[#3b82f6]/30"
              title="看示例"
              onClick={() => onView?.(example)}
            >
              <img src={example} alt="示例" className={`rounded object-cover ${size === "mini" ? "h-6 w-10" : "h-12 w-20"}`} />
              <span className="pr-0.5 text-[10px] font-bold text-[#3b82f6]">示例</span>
            </button>
          )}
        </span>
      )}
      <label
        className={`relative flex cursor-pointer items-center justify-center overflow-hidden rounded-xl border-2 border-dashed border-[#c9daf5] bg-[#f8fbff] text-center transition hover:border-[#3b82f6] ${
          square ? "aspect-square" : size === "mini" ? "h-[64px]" : "aspect-[16/9]"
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
            {onView ? (
              <button type="button" className="absolute inset-0 z-10" aria-label="放大查看" onClick={(e) => { e.preventDefault(); onView(value.url); }} />
            ) : null}
            <img src={value.thumb} alt={label} className="h-full w-full object-cover" />
            <button
              type="button"
              className="absolute right-1 top-1 z-20 rounded-full bg-[#1a2b4a]/80 px-1.5 py-0.5 text-[10px] text-white"
              onClick={(e) => {
                e.preventDefault();
                onClear();
              }}
            >
              移除
            </button>
          </>
        ) : (
          <span className="px-2 text-xs text-[#8aa0c0]">{busy ? "上传中…" : size === "mini" ? "+" : "+ 选填图片"}</span>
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
        <div className="mx-auto flex max-w-[1240px] items-center gap-3 px-4 py-3 sm:px-6">
          <img src={cupLogo} alt="EVO CUP" className="h-9 w-auto" />
          <span className="ml-1 hidden border-l border-white/15 pl-3 text-[11px] tracking-wide text-[#7d93b5] lg:inline">
            {sub} <span aria-hidden="true">✦</span>
          </span>
          {tab && onTab && (
            <nav aria-label="页面切换" className="ml-auto flex items-center gap-1.5 rounded-full bg-white/5 p-1">
              {(
                [
                  { id: "form", label: "填写提交" },
                  { id: "lookup", label: "提交查询" },
                ] as { id: Tab; label: string }[]
              ).map((t) => (
                <button
                  key={t.id}
                  type="button"
                  aria-current={tab === t.id ? "page" : undefined}
                  className={`rounded-full px-4 py-1.5 text-sm font-bold transition ${
                    tab === t.id ? "bg-[#3b82f6] text-white shadow" : "text-[#7d93b5] hover:bg-white/10 hover:text-white"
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
  const lightbox = useCupLightbox();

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
          <div className="rounded-3xl border border-[#dfe9fb] bg-white p-8 text-center shadow-[0_8px_30px_rgba(59,130,246,0.1)]">
            <div className="text-4xl">✅</div>
            <h1 className="mt-3 text-2xl font-black text-[#1a2b4a]">报名已提交</h1>
            <p className="mt-2 text-sm text-[#5a7295]">
              {result.teamName}（{result.teamTag}）已进赛事组名单池。
            </p>
            <div className="mx-auto mt-6 max-w-[380px] rounded-2xl bg-[#f2f7ff] p-4 text-left text-sm text-[#3d5578]">
              <p>· 队长：{result.captainNick}</p>
              <p>· 状态：已收集，等赛事组开通</p>
              <p>· 查账号：切到「提交查询」输队标 {result.teamTag} 查账号密码</p>
              <p>· 改名单：回本页用同一个队标重新提交即可覆盖</p>
            </div>
            <button
              type="button"
              className="mt-6 rounded-full border border-[#c9daf5] bg-white px-6 py-2 text-sm font-bold text-[#3d5578] hover:border-[#3b82f6] hover:text-[#3b82f6]"
              onClick={() => {
                setImages({});
                mut.reset();
              }}
            >
              再填一份
            </button>
          </div>
        </div>
        <CupLightbox src={lightbox.src} onClose={lightbox.close} />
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
      <form
        aria-label="战队报名"
        onSubmit={(e) => {
          e.preventDefault();
          mut.mutate();
        }}
      >
        <div className="mx-auto w-full max-w-[1240px] px-4 py-6 sm:px-6">
          {/* Hero */}
          <div className="mb-5 flex flex-wrap items-end justify-between gap-2">
            <div>
              <h1 className="text-2xl font-black tracking-wide text-white sm:text-3xl">
                世界尽头杯 <span aria-hidden="true" className="text-[#5b9bff]">✦</span> <span className="text-[#5b9bff]">战队报名</span>
              </h1>
              <p className="mt-1.5 text-sm text-[#7d93b5]">队长填一次，全队进名单。账号 · 战队 · 队员 · 图片证明，一屏交完。</p>
            </div>
            <p className="rounded-full bg-white/5 px-3 py-1 text-[11px] text-[#5a7295]">同队标重复提交 = 覆盖更新</p>
          </div>

          {/* 主体：50/50 双栏,列内密排 */}
          <div className="grid gap-4 lg:grid-cols-2">
            {/* 左列 */}
            <div className="grid content-start gap-4">
              <Section no="①" title="我的账号" sub="队长本人">
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field label="登录账号" hint="3-24 位字母/数字/下划线">
                    <input
                      className={inputCls}
                      value={username}
                      onChange={(e) => setUsername(e.target.value)}
                      placeholder="如 dawnsg_cap"
                      name="username"
                      autoCapitalize="none"
                      autoComplete="username"
                      spellCheck={false}
                      required
                    />
                  </Field>
                  <Field label="名称" hint="游戏内昵称">
                    <input
                      className={inputCls}
                      value={nick}
                      onChange={(e) => setNick(e.target.value)}
                      placeholder="如 曙光队长"
                      name="nick"
                      maxLength={24}
                      required
                    />
                  </Field>
                  <div className="sm:col-span-2">
                    <Field label="联系方式" hint="QQ / Overstat，选填">
                      <input className={inputCls} value={contact} onChange={(e) => setContact(e.target.value)} placeholder="选填" name="contact" />
                    </Field>
                  </div>
                </div>
              </Section>

              <Section no="②" title="战队信息">
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field label="战队名称" hint="2-48 字">
                    <input className={inputCls} value={teamName} onChange={(e) => setTeamName(e.target.value)} placeholder="如 曙光列车" name="teamName" required minLength={2} />
                  </Field>
                  <Field label="战队缩写" hint="1-8 位字母/数字，记分表用">
                    <input
                      className={inputCls}
                      value={tag}
                      onChange={(e) => setTag(e.target.value.toUpperCase())}
                      placeholder="如 SG"
                      name="tag"
                      maxLength={8}
                      required
                    />
                  </Field>
                </div>
              </Section>

              <Section no="③" title="队长图片证明" sub="全部选填 · JPG/PNG/WebP ≤2MB">
                <div className="grid grid-cols-2 gap-3">
                  <ImageSlot label="头像" hint="1:1" square value={images.avatar ?? null} busy={uploading === "avatar"} onView={lightbox.open}
                    onPick={(f) => void pickImage("avatar", f)} onClear={() => setImages((p) => ({ ...p, avatar: null }))} />
                  <ImageSlot label="战队图标" hint="队徽" square value={images["team-logo"] ?? null} busy={uploading === "team-logo"} onView={lightbox.open}
                    onPick={(f) => void pickImage("team-logo", f)} onClear={() => setImages((p) => ({ ...p, "team-logo": null }))} />
                  <div className="col-span-2">
                    <ImageSlot label="排位数据" hint="当前段位截图" example={exampleRank} value={images["rank-proof"] ?? null} busy={uploading === "rank-proof"} onView={lightbox.open}
                      onPick={(f) => void pickImage("rank-proof", f)} onClear={() => setImages((p) => ({ ...p, "rank-proof": null }))} />
                  </div>
                  <div className="col-span-2">
                    <ImageSlot label="历史段位" hint="段位勋章页截图" example={exampleHistory} value={images["history-rank"] ?? null} busy={uploading === "history-rank"} onView={lightbox.open}
                      onPick={(f) => void pickImage("history-rank", f)} onClear={() => setImages((p) => ({ ...p, "history-rank": null }))} />
                  </div>
                </div>
              </Section>
            </div>

            {/* 右列：队员 */}
            <div className="grid content-start gap-4">
              <Section no="④" title="队员分配" sub="每人一行 · 账号 + 三图 · 最多 6 人">
                <p className="mb-3 text-[11px] text-[#8aa0c0]">
                  队长自动占 1 号位（账号在左侧①）。空行提交时自动忽略；账号撞名时开通退回随机账号。
                </p>
                <div className="space-y-3">
                  {members.map((m, i) => (
                    <fieldset key={i} className="rounded-xl border border-[#e3ecfa] bg-[#f8fbff] p-3">
                      <legend className="flex items-center gap-2 px-1 text-xs font-bold text-[#3d5578]">
                        <span className="flex h-5 w-5 items-center justify-center rounded-full bg-[#dbe8fb] text-[10px] font-black text-[#3b6fc4]">{i + 2}</span>
                        队员 {i + 2} 号位
                        {members.length > 1 && (
                          <button
                            type="button"
                            className="ml-6 rounded-md px-2 py-0.5 text-xs text-[#8aa0c0] hover:bg-white hover:text-[#e05252]"
                            onClick={() => setMembers((prev) => prev.filter((_, j) => j !== i))}
                          >
                            删除
                          </button>
                        )}
                      </legend>
                      <div className="grid gap-2 sm:grid-cols-3">
                        <Field label="登录账号" hint="选填">
                          <input className={inputCls} value={m.username} autoCapitalize="none" spellCheck={false}
                            onChange={(e) => setMembers((prev) => prev.map((x, j) => (j === i ? { ...x, username: e.target.value.toLowerCase() } : x)))}
                            placeholder="如 sg_m1" name={`member-${i}-username`} />
                        </Field>
                        <Field label="昵称">
                          <input className={inputCls} value={m.nick}
                            onChange={(e) => setMembers((prev) => prev.map((x, j) => (j === i ? { ...x, nick: e.target.value } : x)))}
                            placeholder="游戏昵称" name={`member-${i}-nick`} maxLength={24} />
                        </Field>
                        <Field label="联系方式" hint="选填">
                          <input className={inputCls} value={m.contact}
                            onChange={(e) => setMembers((prev) => prev.map((x, j) => (j === i ? { ...x, contact: e.target.value } : x)))}
                            placeholder="QQ / Overstat" name={`member-${i}-contact`} />
                        </Field>
                      </div>
                      <div className="mt-2 grid grid-cols-3 gap-2">
                        {([
                          { field: "avatarUrl", label: "头像", square: true },
                          { field: "rankShotUrl", label: "排位" },
                          { field: "histRankUrl", label: "历史段位" },
                        ] as { field: "avatarUrl" | "rankShotUrl" | "histRankUrl"; label: string; square?: boolean }[]).map((slot) => (
                          <ImageSlot key={slot.field} label={slot.label} square={slot.square} size="mini"
                            value={m[slot.field] ? { url: m[slot.field], thumb: m[slot.field] } : null}
                            busy={(uploading ?? "").startsWith(`member-${i}-${slot.field}-`)} onView={lightbox.open}
                            onPick={(f) => void pickMemberImage(i, slot.field, f)}
                            onClear={() => setMembers((prev) => prev.map((x, j) => (j === i ? { ...x, [slot.field]: "" } : x)))} />
                        ))}
                      </div>
                    </fieldset>
                  ))}
                </div>
                {members.length < 6 && (
                  <button
                    type="button"
                    className="mt-3 w-full rounded-xl border-2 border-dashed border-[#c9daf5] px-3 py-2.5 text-xs font-bold text-[#3b82f6] transition hover:border-[#3b82f6] hover:bg-[#f2f7ff]"
                    onClick={() => setMembers((prev) => [...prev, { username: "", nick: "", contact: "", avatarUrl: "", rankShotUrl: "", histRankUrl: "" }])}
                  >
                    + 加一名队员（自动多三个上传位）
                  </button>
                )}
              </Section>

              {/* 图片声明（右列底部,跟队员列对齐不留空洞） */}
              <div className="rounded-2xl border border-[#dfe9fb] bg-[#f2f7ff] px-4 py-3 text-xs leading-5 text-[#5a7295]">
                <p className="mb-1 font-bold text-[#3d5578]">图片声明 ✦</p>
                <p>
                  ① 图片仅用于赛事组核对身份与段位、以及杯赛页面展示（战队页 / 排行榜 / 队伍详情）；② 均为自愿提供，不传不影响报名有效性；
                  ③ 提交即视为同意赛事组在站内展示，可随时联系赛事组删除或替换；④ 排位截图需为本账号当前赛季真实段位，历史段位需为本人勋章页——赛事组保留抽查权。
                </p>
              </div>
            </div>
          </div>

          {/* 提交条 */}
          <div className="mt-5 flex flex-wrap items-center gap-3">
            {errText && <div role="alert" className="rounded-xl border border-[#f0c8c8] bg-[#fff5f5] px-4 py-2.5 text-sm text-[#c04545]">{errText}</div>}
            <button
              type="submit"
              disabled={mut.isPending}
              className="ml-auto h-12 rounded-full bg-gradient-to-r from-[#3b82f6] to-[#5b9bff] px-10 text-base font-black text-white shadow-[0_4px_18px_rgba(59,130,246,0.4)] transition hover:brightness-110 disabled:opacity-50"
            >
              {mut.isPending ? "提交中…" : "提交报名 ✦"}
            </button>
          </div>
          <p className="mt-3 text-center text-xs text-[#5a7295]">开通完成后到顶部「提交查询」输队标查账号密码。</p>
        </div>
      </form>
      <CupLightbox src={lightbox.src} onClose={lightbox.close} />
    </StandaloneFrame>
  );
}