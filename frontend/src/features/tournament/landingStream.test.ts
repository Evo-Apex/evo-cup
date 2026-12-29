import { QueryClient } from "@tanstack/react-query";
import { describe, expect, it } from "vitest";
import { qk } from "@/lib/api";
import { refreshLanding } from "./useTournamentStream";

describe("选点事件刷新", () => {
  it("短链接和直接 UUID 都能刷新选点，不改其他赛事或用广播覆盖私人权限", () => {
    const client = new QueryClient();
    const key = ["landing", "event-id", "viewer"];
    const other = ["landing", "other", "viewer"];
    client.setQueryData(qk.tournament("cup-slug"), { tournament: { id: "event-id" } });
    client.setQueryData(other, { canPick: false });
    for (const id of ["cup-slug", "event-id"]) {
      client.setQueryData(key, { canPick: true });
      refreshLanding(client, id);
      expect(client.getQueryState(key)?.isInvalidated).toBe(true);
      expect(client.getQueryData(key)).toEqual({ canPick: true });
      expect(client.getQueryState(other)?.isInvalidated).toBe(false);
    }
    client.clear();
  });
});
