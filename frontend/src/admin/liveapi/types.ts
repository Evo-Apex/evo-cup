import type { LandingOrder } from "@/lib/types";

export type ApexMap = {
  id: string;
  name: string;
  playlist: string;
  spots: { id: string; name: string; en: string; number: number; x: number; y: number }[];
};
export type ApexSlot = { teamId: string; slot: number; name: string; spots: Record<string, string> };
export type RosterTeam = {
  teamId: string;
  name: string;
  tag: string;
  picks: Record<string, string>;
  random?: Record<string, boolean>;
};

export type ApexLegend = { key: string; name: string; en: string; class: string };
export type ApexRound = { playlist: string; manual: boolean; bans: string[]; reason: string };
export type BanReport = {
  bans: string[] | null;
  steps: { game: number; key: string; count: number; reason: string; freed: string }[] | null;
  canApply: boolean;
  warnings: string[] | null;
  problem?: string;
};

export type Plan = { revision: number; source: string; slots: ApexSlot[]; rounds: ApexRound[] };
export type EventData = {
  id: string;
  title: string;
  status: string;
  format: string;
  threshold: number;
  total: number;
  roster: RosterTeam[];
  source: string;
  suggested: ApexSlot[];
  landing?: { mode: string; order: LandingOrder; maps: string[] | null; done: boolean; slots: ApexSlot[] | null };
  plan: Plan;
  next: number;
  reports: BanReport[];
};
export type LiveIndex = {
  mode: "off" | "read" | "test" | "lineup" | "live";
  origin: string;
  psk: boolean;
  maps: ApexMap[];
  legends: ApexLegend[];
  events: { id: string; title: string; status: string }[];
};
export type LiveSettings = {
  mode: "off" | "read" | "test" | "lineup" | "live";
  origin: string;
  psk: string;
  fast: boolean;
  source: "db" | "env";
  env: { mode: string; origin: string; fast: boolean };
  updatedAt: string;
};
export type Room = {
  players: number;
  observers: number;
  teams: { id: number; name: string; players: number; spawnPoint: number }[];
  settings: {
    playlistName: string;
    adminChat: boolean;
    teamRename: boolean;
    selfAssign: boolean;
    aimAssist: boolean;
    anonMode: boolean;
  };
  legends: { reference: string; name: string; banned: boolean }[];
};
export type WireStatus = {
  version: string;
  format: string;
  inGame: boolean;
  lastSeen: string;
  connectedAt?: string;
  frames?: number;
  heartbeats?: number;
  sent?: number;
  matched?: number;
  lastCommand?: string;
  disconnected?: string;
};
export type RoomSession = {
  ticket: string;
  bound: string;
  busy: boolean;
  undo: boolean;
  readAt: string;
  announcement?: string;
  room?: Room;
  status: WireStatus;
  job?: {
    id: string;
    action: string;
    state: "running" | "failed" | "done";
    game: number;
    done: number;
    total: number;
    durationMs?: number;
    message: string;
  };
};
export type ApexClient = {
  id: string;
  label: string;
  expiresAt: string;
  session?: RoomSession;
  previous?: WireStatus;
};
export type Issued = { id: string; url: string; expiresAt: string };
export type Scope = "all" | "names" | "drops" | "bans" | "lineup";
export type RoomAction = "apply" | "restore" | "announce" | "stop" | "read" | "bind" | "unbind";
