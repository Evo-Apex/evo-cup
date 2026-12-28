import { useQuery } from "@tanstack/react-query";

import { api } from "@/lib/api";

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

const IMG_LABELS: { key: keyof CheckinEntry; label: string }[] = [
  { key: "teamLogoUrl", label: "队徽" },
  { key: "captainAvatar", label: "头像" },
  { key: "rankShotUrl", label: "排位" },
  { key: "historyRankShotUrl", label: "历史段位" },
];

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

export default function CupCheckinSubmissions() {
  const q = useQuery({
    queryKey: ["cup-checkins"],
    queryFn: () => api.get<{ items: CheckinEntry[]; total: number }>("/cup/checkin/submissions"),
  });

  const items = q.data?.items ?? [];

  return (
    <StandaloneFrame sub="世界尽头杯 · 提交审核">
    <div className="mx-auto w-full max-w-[960px] px-4 py-10">
      <div className="mb-6 flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-2xl font-black text-[#1a2b4a]">收集页提交</h1>
          <p className="mt-1 text-sm text-[#5a7295]">
            /cup-checkin 收到的全部表单。开通在后台「杯赛名单」页走既有链。
          </p>
        </div>
        <a
          href="/api/cup/checkin/export.csv"
          className="rounded-lg border border-[#c8d8f0] bg-white px-4 py-2 text-xs font-bold text-[#3d5578] hover:border-[#3b82f6]"
        >
          导出 CSV
        </a>
      </div>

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
                  <p className="text-[#1a2b4a]">
                    {e.captainNick}
                    <span className="ml-2 text-xs text-[#5a7295]">@{e.captainUsername || "（自动生成）"}</span>
                    {e.captainContact && <span className="ml-2 text-xs text-[#5a7295]">· {e.captainContact}</span>}
                  </p>
                </div>
                <div className="rounded-lg bg-[#f8fbff] px-3 py-2">
                  <span className="text-xs text-[#8aa0c0]">队员分配（{e.players.length}）</span>
                  <p className="text-[#1a2b4a]">
                    {e.players.length === 0
                      ? "—"
                      : e.players.map((p) => (p.contact ? `${p.nick}（${p.contact}）` : p.nick)).join("、")}
                  </p>
                </div>
              </div>
              {IMG_LABELS.some(({ key }) => e[key]) && (
                <div className="mt-2 flex flex-wrap gap-2">
                  {IMG_LABELS.filter(({ key }) => e[key]).map(({ key, label }) => (
                    <a key={key} href={String(e[key])} target="_blank" rel="noreferrer" className="group block">
                      <img
                        src={String(e[key])}
                        alt={label}
                        className="h-14 rounded-lg border border-[#d8e4f8] object-cover transition group-hover:border-[#3b82f6]"
                      />
                      <span className="mt-0.5 block text-center text-[10px] text-[#8aa0c0]">{label}</span>
                    </a>
                  ))}
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
    </StandaloneFrame>
  );
}