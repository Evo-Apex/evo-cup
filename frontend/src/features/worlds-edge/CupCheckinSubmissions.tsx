import { useState } from "react";

import { useMutation, useQuery } from "@tanstack/react-query";

import { api } from "@/lib/api";
import cupLogo from "./assets/logo.webp";
import { CupLightbox, useCupLightbox } from "./CupLightbox";

/**
 * 世界尽头杯 · 表单提交审核页（波 P126）
 *
 * 公开路径 /cup-checkin/submissions——赛事组自己进（或路径直入），
 * 看全部 form 单。开通走后台「杯赛名单」页的既有开通链。
 */

interface CheckinEntry {
  id: string;
  teamName: string;
  teamTag: string;
  captainNick: string;
  captainUsername: string;
  captainContact: string;
  players: { nick: string; contact?: string }[];
  status: string;
  createdAt: string;
  captainAvatar?: string;
  rankShotUrl?: string;
  historyRankShotUrl?: string;
  teamLogoUrl?: string;
}

/** 波 P126.5 隐私口径：公开列表只露队徽 + 头像；排位/历史/账号/联系方式留在开通链与 CSV。 */
const IMG_LABELS: { key: keyof CheckinEntry; label: string }[] = [
  { key: "teamLogoUrl", label: "队徽" },
  { key: "captainAvatar", label: "头像" },
];

const statusMeta: Record<string, { label: string; cls: string }> = {
  collected: { label: "待开通", cls: "bg-[#fff7e0] text-[#a07818] border-[#eeda9a]" },
  provisioned: { label: "已开通", cls: "bg-[#e8f8ee] text-[#2a7d45] border-[#b8e2c5]" },
  rejected: { label: "已退回", cls: "bg-[#fdecec] text-[#c04545] border-[#f0c8c8]" },
};

function timeText(iso: string) {
  const d = new Date(iso);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

interface LookupCred {
  username: string;
  password: string;
  role: string;
  nick: string;
  avatar?: string;
}
interface LookupResult {
  teamName: string;
  teamTag: string;
  status: string;
  credentials: LookupCred[];
}

export function CupCheckinSubmissionsPanel() {
  const lightbox = useCupLightbox();
  const q = useQuery({
    queryKey: ["cup-checkins"],
    queryFn: () => api.get<{ items: CheckinEntry[]; total: number }>("/cup/checkin/submissions"),
  });

  const [query, setQuery] = useState("");
  const lookup = useMutation({
    mutationFn: (qq: string) => api.get<LookupResult>(`/cup/checkin/lookup?q=${encodeURIComponent(qq)}`),
  });

  const items = q.data?.items ?? [];
  const lk = lookup.data;

  return (
    <div className="mx-auto w-full max-w-[1240px] px-4 py-8 sm:px-6">
      <div className="mb-6 flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-2xl font-black text-[#1a2b4a]">收集页提交</h1>
          <p className="mt-1 text-sm text-[#5a7295]">
            /cup-checkin 收到的全部表单。开通在后台「杯赛名单」页走既有链。
          </p>
        </div>
        <span className="self-start rounded-lg border border-[#dfe9fb] bg-[#f8fbff] px-3 py-1.5 text-[11px] text-[#8aa0c0]">
          公开列表只露队徽 / 头像 / 昵称
        </span>
      </div>

      {/* 波 P126.3：队长查询——输队标查自己那单的账号密码 */}
      <search className="mb-5 block rounded-2xl border border-[#dfe9fb] bg-white p-4 shadow-[0_4px_16px_rgba(59,130,246,0.06)]">
        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (query.trim()) lookup.mutate(query.trim());
          }}
        >
        <div className="flex flex-wrap items-center gap-2">
          <div>
            <p className="text-sm font-black text-[#1a2b4a]">账号查询</p>
            <p className="text-xs text-[#8aa0c0]">队长输队标（或队长账号）查自己的账号密码。开通完成后才显示凭据。</p>
          </div>
          <div className="ml-auto flex gap-2">
            <label className="sr-only" htmlFor="checkin-lookup">队标或队长账号</label>
            <input
              id="checkin-lookup"
              type="search"
              name="q"
              className="h-11 w-56 rounded-xl border border-[#c9daf5] bg-white px-3 text-sm text-[#1a2b4a] outline-none placeholder:text-[#9ab0d0] focus:border-[#3b82f6] focus:ring-2 focus:ring-[#3b82f6]/20"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="队标 / 队长账号"
              autoComplete="off"
            />
            <button
              type="submit"
              className="rounded-xl bg-[#3b82f6] px-5 text-sm font-bold text-white hover:bg-[#2f6fe0] disabled:opacity-50"
              disabled={lookup.isPending}
            >
              {lookup.isPending ? "查询中…" : "查询"}
            </button>
          </div>
        </div>
        {lk && (
          <div className="mt-4 border-t border-[#e3ecfa] pt-4">
            <p className="text-sm font-black text-[#1a2b4a]">
              {lk.teamName} <span className="ml-1 rounded bg-[#f2f7ff] px-1.5 py-0.5 text-xs font-bold text-[#3b82f6]">{lk.teamTag}</span>
              <span className="ml-2 text-xs font-normal text-[#8aa0c0]">{lk.status === "provisioned" ? "已开通" : "未开通——暂无凭据"}</span>
            </p>
            {lk.credentials.length > 0 && (
              <table className="mt-3 w-full text-sm">
                <thead>
                  <tr className="border-b border-[#e3ecfa] text-left text-xs text-[#8aa0c0]">
                    <th className="py-1.5 pr-3 font-bold">角色</th>
                    <th className="py-1.5 pr-3 font-bold">昵称</th>
                    <th className="py-1.5 pr-3 font-bold">账号</th>
                    <th className="py-1.5 font-bold">密码</th>
                  </tr>
                </thead>
                <tbody>
                  {lk.credentials.map((c) => (
                    <tr key={c.username} className="border-b border-[#f0f5fc] last:border-0">
                      <td className="py-2 pr-3">
                        <span className={`rounded-full px-2 py-0.5 text-xs font-bold ${c.role === "captain" ? "bg-[#e8f0ff] text-[#3b6fc4]" : "bg-[#f2f4f8] text-[#5a7295]"}`}>
                          {c.role === "captain" ? "队长" : "队员"}
                        </span>
                      </td>
                      <td className="py-2 pr-3 text-[#1a2b4a]">{c.nick || "—"}</td>
                      <td className="py-2 pr-3 font-mono text-[#1a2b4a]">{c.username}</td>
                      <td className="py-2 font-mono text-[#3d5578]">{c.password}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>
        )}
        {lookup.isError && (
          <p role="alert" className="mt-3 text-sm text-[#c04545]">
            {typeof lookup.error === "object" && lookup.error && "message" in lookup.error
              ? String((lookup.error as { message: string }).message)
              : "查询失败"}
          </p>
        )}
        </form>
      </search>

      {q.isError && <div className="rounded-xl border border-[#f0c8c8] bg-[#fff5f5] p-4 text-sm text-[#c04545]">读取失败</div>}
      {!q.isError && items.length === 0 && (
        <div className="rounded-xl border border-[#d8e4f8] bg-white p-10 text-center text-sm text-[#8aa0c0]">还没有提交</div>
      )}

      <div className="space-y-3">
        {items.map((e) => {
          const meta = statusMeta[e.status] ?? statusMeta.collected;
          return (
            <div key={e.id} className="rounded-xl border border-[#d8e4f8] bg-white p-4 shadow-[0_4px_16px_rgba(59,130,246,0.06)]">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-base font-black text-[#1a2b4a]">{e.teamName}</span>
                <span className="rounded bg-[#f2f7ff] px-1.5 py-0.5 text-xs font-bold text-[#3b82f6]">{e.teamTag}</span>
                <span className={`rounded-full border px-2 py-0.5 text-xs font-bold ${meta.cls}`}>{meta.label}</span>
                <span className="ml-auto text-xs text-[#8aa0c0]">{timeText(e.createdAt)}</span>
              </div>
              <div className="mt-3 grid gap-2 text-sm sm:grid-cols-2">
                <div className="rounded-lg bg-[#f8fbff] px-3 py-2">
                  <span className="text-xs text-[#8aa0c0]">队长</span>
                  <p className="text-[#1a2b4a]">{e.captainNick}</p>
                </div>
                <div className="rounded-lg bg-[#f8fbff] px-3 py-2">
                  <span className="text-xs text-[#8aa0c0]">队员（{e.players.length}）</span>
                  <p className="text-[#1a2b4a]">{e.players.length === 0 ? "—" : e.players.map((p) => p.nick).join("、")}</p>
                </div>
              </div>
              {IMG_LABELS.some(({ key }) => e[key]) && (
                <div className="mt-2 flex flex-wrap gap-2">
                  {IMG_LABELS.filter(({ key }) => e[key]).map(({ key, label }) => (
                    <button key={key} type="button" className="group block" title={`${label} · 点击放大`} onClick={() => lightbox.open(String(e[key]))}>
                      <img
                        src={String(e[key])}
                        alt={label}
                        className="h-14 rounded-lg border border-[#d8e4f8] object-cover transition group-hover:border-[#3b82f6] group-hover:ring-2 group-hover:ring-[#3b82f6]/30"
                      />
                      <span className="mt-0.5 block text-center text-[10px] text-[#8aa0c0]">{label}</span>
                    </button>
                  ))}
                </div>
              )}
            </div>
          );
        })}
      </div>
      <CupLightbox src={lightbox.src} onClose={lightbox.close} />
    </div>
  );
}

/** 深链壳: /cup-checkin/submissions 直达查询 tab(默认导出保留给旧链接)。 */
export default function CupCheckinSubmissions() {
  return (
    <div className="min-h-screen bg-[#0a1424]">
      <header className="border-b border-white/10 bg-[#0d1830]">
        <div className="mx-auto flex max-w-[1200px] items-center gap-3 px-5 py-3">
          <img src={cupLogo} alt="EVO CUP" className="h-9 w-auto" />
          <span className="ml-1 border-l border-white/15 pl-3 text-[11px] tracking-wide text-[#7d93b5]">世界尽头杯 · 提交审核</span>
        </div>
      </header>
      <CupCheckinSubmissionsPanel />
    </div>
  );
}
