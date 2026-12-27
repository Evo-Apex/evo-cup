import { Suspense, lazy } from "react";

import NotFound from "@/pages/NotFound";
import { cupVisible } from "@/lib/siteSettings";
import { useAuthStore } from "@/store/auth";

const WorldsEdgeCup = lazy(() => import("./WorldsEdgeCup"));

/**
 * 世界尽头杯路由闸（波 P118.1）：杯赛页测试期，可见性由后台设计设置管——
 * `cup.enabled` 总闸 + `cup.roles` 角色白名单（空 = 全员）。闸不通过落 404 页。
 * 只挡入口与路由：页面本身是纯静态预览，没有要保护的接口。
 */
export default function CupGate() {
  const role = useAuthStore((state) => state.user?.role ?? null);
  if (!cupVisible(role)) return <NotFound />;
  return (
    <Suspense fallback={null}>
      <WorldsEdgeCup />
    </Suspense>
  );
}
