import { TournamentPicker } from "@/admin/components/TournamentPicker";
import { useSelectedTournament, useTournamentOptions } from "@/admin/components/tournamentSelection";
import { AdminTabs, EmptyBlock, PageHeader, Panel, SkeletonRows } from "../components/AdminKit";
import { TeamCheckin } from "@/features/tournament/TeamCheckin";

/** 波 P137 队伍签到（后台）：选一场赛事，管理签到墙——撤销任何队、清空、导出。 */
export default function Checkins() {
  const [selected, setSelected] = useSelectedTournament();
  const { items, loading } = useTournamentOptions();

  if (loading) return <SkeletonRows />;
  const current = items.find((item) => item.id === selected) ?? items.find((item) => item.status !== "draft") ?? items[0];
  if (!current) {
    return (
      <Panel>
        <EmptyBlock title="还没有赛事" hint="先建一场赛事再开签到" />
      </Panel>
    );
  }

  return (
    <div className="space-y-4">
      <PageHeader
        eyebrow="赛事管理"
        title="队伍签到"
        actions={
          <div className="w-full sm:w-72">
            <TournamentPicker items={items} value={current.id} onChange={(id) => setSelected(id)} />
          </div>
        }
      />
      <AdminTabs
        tabs={[{ key: "wall", label: "签到墙" }]}
        value="wall"
        onChange={() => undefined}
      />
      <Panel className="p-4">
        <TeamCheckin key={current.id} tournamentId={current.id} manage />
      </Panel>
    </div>
  );
}