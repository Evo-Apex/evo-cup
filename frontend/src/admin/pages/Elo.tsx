import { useState } from "react";
import { useSearchParams } from "react-router-dom";

import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";

import { PageHeader } from "../components/AdminKit";
import { HistoryPanel } from "../components/elo/HistoryPanel";
import { ImportPanel } from "../components/elo/ImportPanel";
import { ParamsPanel } from "../components/elo/ParamsPanel";
import { PlayersPanel } from "../components/elo/PlayersPanel";
import { ReflowPanel } from "../components/elo/ReflowPanel";

/** 后台「ELO 和赛果」：导入 Overstat 的赛果、看加减分和撤销、绑定账号和手动改分。 */
export default function EloPage() {
  // 从赛事列表点「导入赛果」过来时带着是哪一场
  const [params] = useSearchParams();
  const [tab, setTab] = useState("import");
  return (
    <div className="space-y-5">
      <PageHeader eyebrow="admin / elo" title="ELO 和赛果" description="导入 Overstat 的 CSV，更新积分榜、每局战绩和选手 ELO。" />
      <Tabs value={tab} onValueChange={setTab} defaultValue="import">
        <TabsList>
          <TabsTrigger value="import">导入赛果</TabsTrigger>
          <TabsTrigger value="reflow">删队重排</TabsTrigger>
          <TabsTrigger value="history">已导入的比赛</TabsTrigger>
          <TabsTrigger value="players">选手分数</TabsTrigger>
          <TabsTrigger value="params">参数</TabsTrigger>
        </TabsList>
        <TabsContent value="import" className="mt-4">
          <ImportPanel target={params.get("tournament") ?? ""} onDone={() => setTab("history")} />
        </TabsContent>
        <TabsContent value="reflow" className="mt-4">
          <ReflowPanel target={params.get("tournament") ?? ""} />
        </TabsContent>
        <TabsContent value="history" className="mt-4">
          <HistoryPanel />
        </TabsContent>
        <TabsContent value="players" className="mt-4">
          <PlayersPanel />
        </TabsContent>
        <TabsContent value="params" className="mt-4">
          <ParamsPanel />
        </TabsContent>
      </Tabs>
    </div>
  );
}
