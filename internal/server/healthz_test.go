package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"relay/internal/protocol"
)

// createRoom 建房并返回房间码。gameType 为空时模拟旧客户端：不发送尾部字段。
func createRoom(t *testing.T, c *testClient, gameType string) string {
	t.Helper()
	w := protocol.NewWriter(protocol.OpCreate)
	w.Len16([]byte("m"))
	w.Len8(nil)
	if gameType != "" {
		w.Len8([]byte(gameType))
	}
	c.send(w.Frame())
	code, _, _, _, _ := decodeState(t, c.waitOp(protocol.OpCreated))
	return code
}

func getHealth(t *testing.T, base string) healthResponse {
	t.Helper()
	resp, err := http.Get(base + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", resp.StatusCode)
	}
	var got healthResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode /healthz: %v", err)
	}
	return got
}

func TestHealthzRoomTypes(t *testing.T) {
	srv := New(Config{}, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	a := dial(t, ts.URL)
	a.hello("a")
	bullsCode := createRoom(t, a, "bulls")

	b := dial(t, ts.URL)
	b.hello("b")
	createRoom(t, b, "plane")

	c := dial(t, ts.URL)
	c.hello("c")
	createRoom(t, c, "")

	got := getHealth(t, ts.URL)
	if !got.OK || got.Rooms != 3 {
		t.Fatalf("health = %+v, want ok with 3 rooms", got)
	}
	if got.GameTypes["bulls"] != 1 || got.GameTypes["plane"] != 1 {
		t.Fatalf("gameTypes = %v, want bulls=1 plane=1", got.GameTypes)
	}
	if got.Untyped != 1 {
		t.Fatalf("untyped = %d, want 1", got.Untyped)
	}
	if _, ok := got.GameTypes[""]; ok {
		t.Fatalf("gameTypes must not contain empty key: %v", got.GameTypes)
	}
	if got.Rooms != got.GameTypes["bulls"]+got.GameTypes["plane"]+got.Untyped {
		t.Fatalf("rooms != sum(gameTypes) + untyped: %+v", got)
	}

	// 房间销毁并从 registry 删除后，统计应立即下降。
	rm, ok := srv.reg.Get(bullsCode)
	if !ok {
		t.Fatalf("room %q not found", bullsCode)
	}
	rm.Shutdown()
	deadline := time.Now().Add(2 * time.Second)
	for {
		got = getHealth(t, ts.URL)
		if got.Rooms == 2 && got.GameTypes["bulls"] == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("stats did not drop after shutdown: %+v", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := got.GameTypes["bulls"]; ok {
		t.Fatalf("zero-count type should be absent: %v", got.GameTypes)
	}
	if got.Untyped != 1 {
		t.Fatalf("untyped = %d after shutdown, want 1", got.Untyped)
	}
}
