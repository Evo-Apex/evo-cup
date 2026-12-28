/**
 * 杯页 · 登录玩家板块（波 P119）——世界尽头杯的「一页办完」。
 *
 * 四块：
 *   我的账号  资料完善（昵称/QQ/简介/头像/段位截图）+ 改密码——
 *             全部打现成接口（PATCH /me、PATCH /me/password、POST /api/uploads），
 *             资料是全站本体：这批玩家以后报社区赛直接带着走。
 *   我的战队  队名/角色/审核状态；采集单状态步进（已收录 → 已开通）。
 *   反馈面板  报名列表 + reviewStatus 审核线 + 备注。
 *   队长报名  系列赛事列表，队长从这里进赛事页报名（复用既有报名流）。
 *
 * 数据一口：GET /api/cup/me。没队的玩家只看到「我的账号」。
 */
import { useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import { useAuthStore } from "@/store/auth";
import { api } from "@/lib/api";
import { ImageUpload } from "@/components/ui/image-upload";
import { formatDateTime } from "@/lib/format";

type CupPlayer = { nick: string; contact?: string };

type CupEntry = {
  id: string;
  eventKey: string;
  teamName: string;
  teamTag: string;
  captainNick: string;
  captainContact: string;
  players: CupPlayer[];
  status: "collected" | "provisioned" | "rejected";
  builtTeamId: string;
  adminNote: string;
  /** 波 P121：晋级阶段（后台总积分榜页设置），空 = 未晋级。 */
  advanceStage?: string;
  advancedAt?: string | null;
  createdAt: string;
};

type CupTeam = {
  id: string;
  name: string;
  tag: string;
  logoUrl: string;
  verifyStatus: string;
  status: string;
};

type CupRegistration = {
  id: string;
  status: string;
  reviewStatus: string;
  reviewNote: string;
  slot: string;
  createdAt: string;
  tournament?: { id: string; slug: string; title: string; status: string; startsAt: string };
};

type CupTournament = {
  id: string;
  slug: string;
  title: string;
  status: string;
  startsAt: string;
  stage: string;
};

type CupMe = {
  eventKey: string;
  entry: CupEntry | null;
  team: CupTeam | null;
  memberRole: string;
  isCaptain: boolean;
  registrations: CupRegistration[];
  seriesTournaments: CupTournament[];
};

const ENTRY_STEPS = [
  { key: "collected", label: "名单已收录" },
  { key: "provisioned", label: "账号战队已开通" },
] as const;

/** 晋级阶段中文（与后台 CupStandings / 后端 CupAdvanceStages 一致）。 */
const STAGE_LABELS: Record<string, string> = {
  top4: "海选前4保送",
  wildcard16: "总榜前16补位",
  round2: "海选轮2",
  final40: "40强",
  groupAB: "A/B 分组",
  final20: "决赛20强",
};

const CHIP: Record<string, string> = {
  collected: "cup-chip-wait",
  provisioned: "cup-chip-ok",
  rejected: "cup-chip-off",
  pending: "cup-chip-wait",
  approved: "cup-chip-ok",
  waitlisted: "cup-chip-wait",
  none: "cup-chip-mute",
  rejected_reg: "cup-chip-off",
  open: "cup-chip-ok",
  live: "cup-chip-ok",
  finished: "cup-chip-mute",
};

function Chip({ value, text }: { value: string; text: string }) {
  return <span className={`cup-chip ${CHIP[value] ?? "cup-chip-mute"}`}>{text}</span>;
}

function EntryStepper({ entry }: { entry: CupEntry }) {
  const reached = entry.status === "provisioned" ? 2 : entry.status === "collected" ? 1 : 0;
  return (
    <ol className="cup-steps">
      {ENTRY_STEPS.map((step, i) => (
        <li key={step.key} className={i < reached ? "done" : ""}>
          <i />
          {step.label}
        </li>
      ))}
      <li className={reached >= 2 ? "done" : ""}>
        <i />
        完善资料并报名
      </li>
    </ol>
  );
}

/** 我的账号：资料 + 图片 + 密码。全部现成接口，保存后回写 auth store。 */
function AccountPanel() {
  const qc = useQueryClient();
  const user = useAuthStore((s) => s.user);
  const setUser = useAuthStore((s) => s.setUser);
  const [nickname, setNickname] = useState(user?.nickname ?? "");
  const [qq, setQq] = useState(user?.qq ?? "");
  const [bio, setBio] = useState(user?.bio ?? "");
  const [avatarUrl, setAvatarUrl] = useState(user?.avatarUrl ?? "");
  const [rankShot, setRankShot] = useState(user?.rankScreenshotUrl ?? "");
  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");

  const profileMut = useMutation({
    mutationFn: () =>
      api.patch("/me", {
        nickname: nickname.trim(),
        qq: qq.trim(),
        bio: bio.trim(),
        avatarUrl,
        rankScreenshotUrl: rankShot,
      }),
    onSuccess: (updated) => {
      const next = (updated as { user?: NonNullable<typeof user> } | null)?.user;
      if (next) setUser(next);
      qc.invalidateQueries({ queryKey: ["me"] });
      toast.success("资料已保存");
    },
    onError: (e: Error) => toast.error(e.message),
  });

  const passwordMut = useMutation({
    mutationFn: () => api.patch("/me/password", { currentPassword, newPassword }),
    onSuccess: () => {
      setCurrentPassword("");
      setNewPassword("");
      toast.success("密码已修改——分发清单里的初始密码作废");
    },
    onError: (e: Error) => toast.error(e.message),
  });

  return (
    <div className="paper cup-card">
      <h3>我的账号</h3>
      <p className="cup-sub">账号由赛事组开通；资料完善后报社区赛事直接复用，不用重复填。</p>
      <div className="cup-form">
        <label className="cup-field">
          <span>昵称</span>
          <input className="cup-input" value={nickname} maxLength={24} onChange={(e) => setNickname(e.target.value)} />
        </label>
        <label className="cup-field">
          <span>QQ</span>
          <input className="cup-input" value={qq} maxLength={16} onChange={(e) => setQq(e.target.value)} />
        </label>
        <label className="cup-field">
          <span>简介</span>
          <input className="cup-input" value={bio} maxLength={280} onChange={(e) => setBio(e.target.value)} />
        </label>
        <div className="cup-uploads">
          <ImageUpload value={avatarUrl} onChange={setAvatarUrl} kind="avatar" label="头像" />
          <ImageUpload value={rankShot} onChange={setRankShot} kind="rank-proof" label="段位截图" hint="赛事组核对身份用" />
        </div>
        <button className="btn gold" type="button" disabled={profileMut.isPending} onClick={() => profileMut.mutate()}>
          保存资料
        </button>
      </div>
      <div className="cup-form cup-password">
        <h4>修改密码</h4>
        <label className="cup-field">
          <span>当前密码</span>
          <input
            className="cup-input"
            type="password"
            value={currentPassword}
            onChange={(e) => setCurrentPassword(e.target.value)}
            autoComplete="current-password"
          />
        </label>
        <label className="cup-field">
          <span>新密码</span>
          <input
            className="cup-input"
            type="password"
            value={newPassword}
            onChange={(e) => setNewPassword(e.target.value)}
            autoComplete="new-password"
          />
        </label>
        <button
          className="btn light"
          type="button"
          disabled={currentPassword.length === 0 || newPassword.length < 8 || passwordMut.isPending}
          onClick={() => passwordMut.mutate()}
        >
          修改密码
        </button>
      </div>
    </div>
  );
}

/** 我的战队 + 反馈面板 + 队长报名区。 */
function TeamPanels({ me }: { me: CupMe }) {
  const entry = me.entry;
  return (
    <div className="cup-side">
      {me.team ? (
        <div className="paper cup-card">
          <h3>我的战队</h3>
          <div className="cup-team-head">
            <span className="team-shield" style={{ backgroundColor: "#1c61d7" }}>
              {me.team.tag}
            </span>
            <div>
              <strong>{me.team.name}</strong>
              <div className="cup-chips">
                <Chip value={me.isCaptain ? "approved" : me.memberRole === "member" ? "none" : me.memberRole} text={me.isCaptain ? "队长" : me.memberRole === "member" ? "队员" : me.memberRole} />
                <Chip value={me.team.verifyStatus} text={me.team.verifyStatus === "approved" ? "战队已过审" : me.team.verifyStatus === "pending" ? "战队审核中" : me.team.verifyStatus === "rejected" ? "战队被退回" : "战队待审核"} />
              </div>
            </div>
          </div>
          {entry && (
            <>
              <EntryStepper entry={entry} />
              {entry.advanceStage && (
                <p className="cup-note">
                  晋级阶段:<strong>{STAGE_LABELS[entry.advanceStage] ?? entry.advanceStage}</strong>
                </p>
              )}
              {entry.adminNote && <p className="cup-note">赛事组备注:{entry.adminNote}</p>}
              {entry.status === "rejected" && <p className="cup-note cup-note-off">名单资料被退回,等赛事组联系修改。</p>}
            </>
          )}
          {!entry && <p className="cup-note">名单还没导入或你的队不在本批名单里——账号已开通,资料先完善起来。</p>}
        </div>
      ) : (
        <div className="paper cup-card">
          <h3>我的战队</h3>
          <p className="cup-note">你还没进队。拿到赛事组发的账号登录后,这里会显示你的战队与名单进度。</p>
        </div>
      )}

      {(me.registrations ?? []).length > 0 && (
        <div className="paper cup-card">
          <h3>报名与反馈</h3>
          <ul className="cup-regs">
            {(me.registrations ?? []).map((r) => (
              <li key={r.id}>
                <Link to={`/tournaments/${r.tournament?.slug ?? r.tournament?.id ?? ""}`}>{r.tournament?.title ?? "赛事"}</Link>
                <span className="cup-chips">
                  {r.reviewStatus && <Chip value={r.reviewStatus} text={r.reviewStatus === "approved" ? "审核通过" : r.reviewStatus === "pending" ? "审核中" : "被退回"} />}
                  {!r.reviewStatus && <Chip value={r.status} text={r.status === "approved" ? "已录取" : r.status === "pending" ? "待审核" : r.status} />}
                </span>
                {r.reviewNote && <small className="cup-note">{r.reviewNote}</small>}
              </li>
            ))}
          </ul>
        </div>
      )}

      {me.isCaptain && (me.seriesTournaments ?? []).length > 0 && (
        <div className="paper cup-card">
          <h3>系列赛事 · 队长报名</h3>
          <p className="cup-sub">队长从这里进赛事报名;队员看进度就好。</p>
          <ul className="cup-series">
            {(me.seriesTournaments ?? []).map((t) => (
              <li key={t.id}>
                <div>
                  <strong>{t.title}</strong>
                  {t.stage && <small className="cup-stage">{t.stage}</small>}
                </div>
                <span className="cup-chips">
                  <Chip value={t.status} text={t.status === "registration_open" ? "报名中" : t.status === "live" ? "进行中" : t.status === "finished" ? "已结束" : t.status} />
                  <Link className="cup-link" to={`/tournaments/${t.slug || t.id}`}>
                    去报名
                  </Link>
                </span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}

export function CupPlayerPanels() {
  const user = useAuthStore((s) => s.user);
  const meQ = useQuery({
    queryKey: ["cup-me"],
    queryFn: () => api.get<CupMe>("/cup/me"),
    enabled: !!user,
  });
  if (!user) return null;
  const me = meQ.data;
  if (meQ.isPending || !me) {
    return (
      <div className="cup-panels">
        <div className="paper cup-card">
          <h3>我的比赛</h3>
          <p className="cup-note">读取杯赛数据…</p>
        </div>
      </div>
    );
  }
  return (
    <div className="cup-panels">
      <div className="cup-grid">
        <AccountPanel />
        <TeamPanels me={me} />
      </div>
    </div>
  );
}