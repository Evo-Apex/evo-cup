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

  const mut = useMutation({
    mutationFn: () =>
      api.post<CheckinResult>("/cup/checkin", {
        captainUsername: username,
        captainNick: nick,
        captainContact: contact,
        teamName,
        teamTag: tag,
        members: members.filter((m) => m.nick.trim() !== ""),
      }),
  });

  const result = mut.data;
  const errText =
    mut.error && typeof mut.error === "object" && "message" in mut.error
      ? String((mut.error as { message: string }).message)
      : "";

  if (result) {
    return (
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
            onClick={() => mut.reset()}
          >
            再填一份
          </button>
        </div>
      </div>
    );
  }

  return (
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
  );
}