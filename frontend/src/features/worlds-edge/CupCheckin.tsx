import { useState } from "react";
import { useMutation } from "@tanstack/react-query";

import { api } from "@/lib/api";

/**
 * 世界尽头杯 · 队长收集页（波 P126）
 *
 * 公开路径 /cup-checkin——不进导航，二维码（后台二维码生成）+ 路径直入。
 * 队长填三段：我的账号 / 战队信息 / 队员分配，落 cup_entries
 * source=form，走 P119 既有开通链。同队标重交 = 覆盖更新。
 */

interface CheckinMember {
  nick: string;
  contact: string;
}

interface CheckinResult {
  id: string;
  teamName: string;
  teamTag: string;
  captainNick: string;
  status: string;
}

/** 图片槽：kind 对应后端上传白名单；value 是 /uploads/ 路径。 */
interface ImageSlotState {
  url: string;
  thumb?: string;
}

const IMAGE_SLOTS: { kind: string; label: string; hint: string; square?: boolean }[] = [
  { kind: "avatar", label: "头像", hint: "1:1", square: true },
  { kind: "rank-proof", label: "排位数据", hint: "当前段位截图" },
  { kind: "history-rank", label: "历史段位", hint: "段位勋章页截图" },
  { kind: "team-logo", label: "战队图标", hint: "队徽 / 队标" },
];

async function uploadCheckinImage(kind: string, file: File): Promise<ImageSlotState> {
  const fd = new FormData();
  fd.append("file", file);
  const r = await fetch(`/api/cup/checkin/upload?kind=${kind}`, { method: "POST", body: fd });
  const j = (await r.json()) as { data?: { url?: string; thumbUrl?: string }; error?: { message?: string } };
  if (!r.ok || !j.data?.url) throw new Error(j.error?.message ?? "上传失败");
  return { url: j.data.url, thumb: j.data.thumbUrl || j.data.url };
}

function ImageSlot({
  slot, value, busy, onPick, onClear,
}: {
  slot: (typeof IMAGE_SLOTS)[number];
  value: ImageSlotState | null;
  busy: boolean;
  onPick: (f: File) => void;
  onClear: () => void;
}) {
  return (
    <div>
      <span className="mb-1 block text-xs font-bold text-[#3d5578]">
        {slot.label} <span className="ml-1 font-normal text-[#8aa0c0]">{slot.hint}</span>
      </span>
      <label
        className={`relative flex cursor-pointer items-center justify-center overflow-hidden rounded-lg border border-dashed border-[#c8d8f0] bg-[#f8fbff] text-center transition hover:border-[#3b82f6] ${
          slot.square ? "aspect-square" : "aspect-[16/9]"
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
            <img src={value.thumb} alt={slot.label} className="h-full w-full object-cover" />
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

/** 波 P126.2：独立单页壳——不进 AppShell,自带深色杯赛身份头。 */
function StandaloneFrame({ children, sub }: { children: React.ReactNode; sub: string }) {
  return (
    <div className="min-h-screen bg-[#0a1424]">
      <header className="border-b border-white/10 bg-[#0d1830]">
        <div className="mx-auto flex max-w-[960px] items-center gap-3 px-5 py-4">
          <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-[#3b82f6] text-sm font-black text-white">E</span>
          <div>
            <p className="text-sm font-black tracking-[0.2em] text-white">EVO CUP</p>
            <p className="text-[10px] text-[#7d93b5]">{sub}</p>
          </div>
        </div>
      </header>
      {children}
    </div>
  );
}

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

export default function CupCheckin() {
  const [username, setUsername] = useState("");
  const [nick, setNick] = useState("");
  const [contact, setContact] = useState("");
  const [teamName, setTeamName] = useState("");
  const [tag, setTag] = useState("");
  const [members, setMembers] = useState<CheckinMember[]>([{ nick: "", contact: "" }]);
  const [images, setImages] = useState<Record<string, ImageSlotState | null>>({});
  const [uploading, setUploading] = useState<string | null>(null);

  const pickImage = async (kind: string, file: File) => {
    setUploading(kind);
    try {
      const v = await uploadCheckinImage(kind, file);
      setImages((prev) => ({ ...prev, [kind]: v }));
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
  const errText =
    mut.error && typeof mut.error === "object" && "message" in mut.error
      ? String((mut.error as { message: string }).message)
      : "";

  if (result) {
    return (
      <StandaloneFrame sub="世界尽头杯 · 战队报名">
      <div className="mx-auto w-full max-w-[640px] px-4 py-14">
        <div className="rounded-2xl border border-[#d8e4f8] bg-white p-8 text-center shadow-[0_8px_30px_rgba(59,130,246,0.08)]">
          <div className="text-4xl">✅</div>
          <h1 className="mt-3 text-2xl font-black text-[#1a2b4a]">报名已提交</h1>
          <p className="mt-2 text-sm text-[#5a7295]">
            {result.teamName}（{result.teamTag}）已进赛事组名单池。
          </p>
          <div className="mx-auto mt-6 max-w-[380px] rounded-xl bg-[#f2f7ff] p-4 text-left text-sm text-[#3d5578]">
            <p>· 队长：{result.captainNick}</p>
            <p>· 状态：已收集，等赛事组开通</p>
            <p>· 改名单：回原页面用同一个队标 <b>{result.teamTag}</b> 重新提交即可覆盖</p>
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

  return (
    <StandaloneFrame sub="世界尽头杯 · 战队报名">
    <div className="mx-auto w-full max-w-[720px] px-4 py-10 sm:py-14">
      <div className="mb-8 text-center">
        <div className="text-3xl font-black tracking-wide text-[#1a2b4a]">
          世界尽头杯 · <span className="text-[#3b82f6]">战队报名</span>
        </div>
        <p className="mt-2 text-sm text-[#5a7295]">队长填写一次，全队进名单。账号 + 战队信息 + 队员分配。</p>
      </div>

      <div className="space-y-5 rounded-2xl border border-[#d8e4f8] bg-white p-6 shadow-[0_8px_30px_rgba(59,130,246,0.08)] sm:p-8">
        <section>
          <h2 className="mb-3 border-l-4 border-[#3b82f6] pl-2 text-sm font-black text-[#1a2b4a]">① 我的账号</h2>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="登录账号" hint="3-24 位字母/数字/下划线">
              <input className={inputCls} value={username} onChange={(e) => setUsername(e.target.value)} placeholder="如 dawnsg_cap" />
            </Field>
            <Field label="名称" hint="游戏内昵称，最多 24 字">
              <input className={inputCls} value={nick} onChange={(e) => setNick(e.target.value)} placeholder="如 曙光队长" />
            </Field>
            <div className="sm:col-span-2">
              <Field label="联系方式" hint="QQ / Overstat，选填">
                <input className={inputCls} value={contact} onChange={(e) => setContact(e.target.value)} placeholder="选填" />
              </Field>
            </div>
          </div>
        </section>

        <section>
          <h2 className="mb-3 border-l-4 border-[#3b82f6] pl-2 text-sm font-black text-[#1a2b4a]">② 战队信息</h2>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="战队名称" hint="2-48 字">
              <input className={inputCls} value={teamName} onChange={(e) => setTeamName(e.target.value)} placeholder="如 曙光列车" />
            </Field>
            <Field label="战队缩写" hint="1-8 位字母/数字，记分表用">
              <input className={inputCls} value={tag} onChange={(e) => setTag(e.target.value.toUpperCase())} placeholder="如 SG" maxLength={8} />
            </Field>
          </div>
        </section>

        <section>
          <h2 className="mb-1 border-l-4 border-[#3b82f6] pl-2 text-sm font-black text-[#1a2b4a]">③ 队员分配</h2>
          <p className="mb-3 pl-3 text-xs text-[#8aa0c0]">队长自动占 1 号位，这里填其余队员（最多 6 人）。空行提交时自动忽略。</p>
          <div className="space-y-2">
            {members.map((m, i) => (
              <div key={i} className="flex items-center gap-2">
                <span className="w-10 shrink-0 text-center text-xs font-bold text-[#8aa0c0]">{i + 2}号</span>
                <input
                  className={inputCls}
                  value={m.nick}
                  onChange={(e) => setMembers((prev) => prev.map((x, j) => (j === i ? { ...x, nick: e.target.value } : x)))}
                  placeholder="昵称"
                />
                <input
                  className={inputCls}
                  value={m.contact}
                  onChange={(e) => setMembers((prev) => prev.map((x, j) => (j === i ? { ...x, contact: e.target.value } : x)))}
                  placeholder="联系方式（选填）"
                />
                <button
                  className="shrink-0 rounded-md px-2 py-1 text-xs text-[#8aa0c0] hover:bg-[#f2f7ff] hover:text-[#e05252]"
                  onClick={() => setMembers((prev) => prev.filter((_, j) => j !== i))}
                >
                  删
                </button>
              </div>
            ))}
          </div>
          {members.length < 6 && (
            <button
              className="mt-2 rounded-lg border border-dashed border-[#c8d8f0] px-3 py-1.5 text-xs font-bold text-[#3b82f6] hover:border-[#3b82f6]"
              onClick={() => setMembers((prev) => [...prev, { nick: "", contact: "" }])}
            >
              + 加一名队员
            </button>
          )}
        </section>

        <section>
          <h2 className="mb-1 border-l-4 border-[#3b82f6] pl-2 text-sm font-black text-[#1a2b4a]">④ 图片证明（选填）</h2>
          <p className="mb-3 pl-3 text-xs text-[#8aa0c0]">全部选填，不强制。JPG / PNG / WebP，单张 ≤ 2MB。</p>
          <div className="grid gap-3 sm:grid-cols-2">
            {IMAGE_SLOTS.map((slot) => (
              <ImageSlot
                key={slot.kind}
                slot={slot}
                value={images[slot.kind] ?? null}
                busy={uploading === slot.kind}
                onPick={(f) => void pickImage(slot.kind, f)}
                onClear={() => setImages((prev) => ({ ...prev, [slot.kind]: null }))}
              />
            ))}
          </div>
          <div className="mt-3 rounded-lg bg-[#f2f7ff] px-4 py-3 text-xs leading-5 text-[#5a7295]">
            <p className="mb-1 font-bold text-[#3d5578]">图片声明</p>
            <p>
              ① 以上图片仅用于赛事组核对身份与段位、以及杯赛页面展示（战队页 / 排行榜 / 队伍详情）；
              ② 均为自愿提供，不传不影响报名有效性；
              ③ 提交即视为同意赛事组在站内展示上述图片，可随时联系赛事组删除或替换；
              ④ 排位截图需为本账号当前赛季真实段位，历史段位需为本人段位勋章页——赛事组保留抽查权。
            </p>
          </div>
        </section>

        {errText && (
          <div className="rounded-lg border border-[#f0c8c8] bg-[#fff5f5] px-4 py-2.5 text-sm text-[#c04545]">{errText}</div>
        )}

        <button
          className="h-11 w-full rounded-xl bg-[#3b82f6] text-sm font-black text-white shadow-[0_4px_14px_rgba(59,130,246,0.35)] hover:bg-[#2f6fe0] disabled:opacity-50"
          disabled={mut.isPending || !username.trim() || !nick.trim() || !teamName.trim() || !tag.trim()}
          onClick={() => mut.mutate()}
        >
          {mut.isPending ? "提交中…" : "提交报名"}
        </button>
        <p className="text-center text-xs text-[#8aa0c0]">同队标重复提交 = 覆盖更新；已开通的队改名单请联系赛事组。</p>
      </div>
    </div>
    </StandaloneFrame>
  );
}