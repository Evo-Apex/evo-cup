package apexwire

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestSameMembersChecksEachSeatIndependently(t *testing.T) {
	const (
		observer = `{"teamId":1,"nucleusHash":"observer","hardwareName":"PC"}`
		waiting  = `{"nucleusHash":"waiting","hardwareName":"PC"}` // ProtoJSON 可省略 teamId=0
		first    = `{"teamId":2,"nucleusHash":"first","hardwareName":"PC"}`
		mate     = `{"teamId":2,"nucleusHash":"mate","hardwareName":"PC"}`
		second   = `{"teamId":3,"nucleusHash":"second","hardwareName":"PC"}`
		noID     = `{"teamId":1}`
		partial  = `{"teamId":2,"nucleusHash":" "}`
	)
	swapA := strings.Replace(first, "first", "second", 1)
	swapB := strings.Replace(second, "second", "first", 1)
	join := func(rows ...string) string { return strings.Join(rows, ",") }
	for _, tc := range []struct {
		name, before, after string
		same                bool
	}{
		{"anonymous-observer-swap", join(noID, first, second), join(noID, swapA, swapB), false},
		{"anonymous-waiting", join(`{}`, first), join(`{"teamId":0}`, swapA), false},
		{"partial-other-team", join(first, partial, second), join(first, partial, swapB), false},
		{"only-later-partial", join(first, mate, second), join(first, partial, swapB), false},
		{"observer-replaced", join(observer, partial), join(strings.Replace(observer, "observer", "other", 1), partial), false},
		{"waiting-replaced", join(waiting, noID), join(strings.Replace(waiting, "waiting", "other", 1), noID), false},
		{"waiting-observer-swap", join(waiting, observer, partial),
			join(strings.Replace(waiting, "waiting", "observer", 1), strings.Replace(observer, "observer", "waiting", 1), partial), false},
		{"same-seat-reordered", join(noID, first, mate), join(mate, noID, first), true},
		{"same-seat-replaced", join(noID, first, mate), join(first, noID, swapA), false},
		{"partial-counts-only", join(first, mate, second), join(first, partial, second), true},
		{"moved-anonymous", join(noID, first, partial), join(noID, first, `{"teamId":3}`), false},
		{"missing-platform-elsewhere", join(`{"teamId":1,"nucleusHash":"observer"}`, first),
			join(observer, strings.Replace(first, "PC", "console", 1)), false},
		{"malformed-id-elsewhere", join(`{"teamId":1,"nucleusHash":42}`, second), join(observer, swapB), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, after := membershipLobby(t, tc.before), membershipLobby(t, tc.after)
			if before.SameMembers(after) != tc.same || after.SameMembers(before) != tc.same {
				t.Fatal("分队位的成员核对结果不符")
			}
		})
	}
}

func TestSeatStampStaysPrivateWithPartialData(t *testing.T) {
	left := membershipLobby(t, `{"teamId":1},{"teamId":2,"nucleusHash":"private-one","hardwareName":"private-platform"}`)
	right := membershipLobby(t, `{"teamId":1},{"teamId":2,"nucleusHash":"private-two","hardwareName":"private-platform"}`)
	if left.SameMembers(right) || left.PublicView().members != nil || !left.PublicView().SameMembers(right) {
		t.Fatal("内部应能识别替换，公开会话不得携带席位摘要")
	}
	a, err := json.Marshal(left)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(right.PublicView())
	if err != nil || !bytes.Equal(a, b) || bytes.Contains(a, []byte("private-")) {
		t.Fatal("仅成员标识变化，不得改变公开序列化结果")
	}
}
