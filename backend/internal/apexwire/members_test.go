package apexwire

import (
	"encoding/json"
	"strings"
	"testing"
)

func membershipLobby(t *testing.T, players string) Room {
	t.Helper()
	var r Room
	raw := `{"playerToken":"sim-room-only","teams":[{"id":3},{"id":1},{"id":2}],"players":[` + players + `]}`
	if err := r.readLobby([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSameMembersIgnoresOrderAndDisplayNames(t *testing.T) {
	const observer = `{"teamId":1,"nucleusHash":"viewer","hardwareName":"PC"}`
	const first = `{"teamId":2,"nucleusHash":"first","hardwareName":"PC","name":"A"}`
	const second = `{"teamId":3,"nucleusHash":"second","hardwareName":"PC"}`
	original := membershipLobby(t, observer+","+first+","+second)
	for _, tc := range []struct {
		name, players string
		same          bool
	}{
		{"reordered", second + "," + observer + `,{"teamId":"2","nucleusHash":"first","hardwareName":"pc","name":"另一个显示名"}`, true},
		{"replacement", observer + "," + strings.Replace(first, "first", "replacement", 1) + "," + second, false},
		{"swap", observer + "," + strings.Replace(first, "first", "second", 1) + "," + strings.Replace(second, "second", "first", 1), false},
		{"observer", strings.Replace(observer, "viewer", "new-viewer", 1) + "," + first + "," + second, false},
		{"platform", observer + "," + strings.Replace(first, "PC", "console", 1) + "," + second, false},
		{"missing-platform", observer + `,{"teamId":2,"nucleusHash":"first"},` + second, true},
		{"replacement-without-platform", observer + `,{"teamId":2,"nucleusHash":"replacement"},` + second, false},
		{"partial-identifiers", observer + `,{"teamId":2},` + second, true},
		{"no-identifiers", `{"teamId":1},{"teamId":2},{"teamId":3}`, true},
		{"no-id-observer-moved", `{},{"teamId":2},{"teamId":3}`, false},
		{"no-id-count-changed", `{"teamId":1},{"teamId":2},{"teamId":3},{}`, false},
		{"no-id-seat-changed", `{"teamId":1},{"teamId":3},{"teamId":3}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			actual := membershipLobby(t, tc.players)
			if original.SameMembers(actual) != tc.same || actual.SameMembers(original) != tc.same {
				t.Fatal("房间成员比较错误")
			}
		})
	}
}

func TestPublicRoomDropsPrivateMemberStamp(t *testing.T) {
	r := membershipLobby(t, `{"teamId":2,"nucleusHash":"account-only","hardwareName":"platform-only","name":"display-only"}`)
	public := r.PublicView()
	if r.members == nil || r.Token == "" || public.members != nil || public.Token != "" {
		t.Fatal("公开快照未剥离内部标识或损坏了原快照")
	}
	data, err := json.Marshal(r)
	if err != nil || strings.Contains(string(data), "-only") || strings.Contains(string(data), "members") {
		t.Fatal("序列化包含私有房间或成员字段")
	}
	// 旧版快照只有人数，仍可比较；不能因为缺标识而跳过人数变化。
	if !r.SameMembers(public) {
		t.Fatal("缺少标识不应误报换人")
	}
	public.Players++
	if r.SameMembers(public) {
		t.Fatal("旧快照跳过了人数检查")
	}
}
