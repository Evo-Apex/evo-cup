import { useQuery } from "@tanstack/react-query";
import { useSearchParams } from "react-router-dom";

import { PageHeader } from "@/components/hud";
import { api } from "@/lib/api";
import type { TournamentView } from "@/lib/types";
import { QrPanel } from "@/features/qr/QrPanel";

/**
 * 波 P116：后台二维码生成页 /admin/qr。
 *
 * 赛事行的「二维码」按钮带 ?t=<slug> 深链进来——预设直接落「赛事详情」并选中那场。
 * 赛事选择器吃公开列表接口（limit=100，报名中的排前），一分钟 stale。
 */
export function QrCodePage() {
  const [params] = useSearchParams();
  const initialSlug = params.get("t") ?? "";

  const query = useQuery({
    queryKey: ["qr", "tournaments"],
    queryFn: () => api.get<{ items?: TournamentView[] } | TournamentView[]>("/tournaments?limit=100"),
    staleTime: 60_000,
  });

  const raw = query.data;
  const list = Array.isArray(raw) ? raw : (raw?.items ?? []);

  return (
    <div className="space-y-5">
      <PageHeader
        title="二维码"
        description="把站内任意页面做成二维码——桌贴、易拉宝、群公告、直播覆盖层，扫码直达。赛事行按钮带 slug 跳进来即预填。"
      />
      <QrPanel tournaments={list} initialSlug={initialSlug} />
    </div>
  );
}

export default QrCodePage;