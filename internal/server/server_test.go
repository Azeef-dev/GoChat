package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"gochat/internal/chat"
	"gochat/internal/config"
	"gochat/internal/ratelimit"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()

	cfg := config.Config{Port: "0", Rooms: []string{"general", "tech"}}

	hub := chat.NewHub(cfg.Rooms, nil)
	go hub.Run()

	s := New(cfg, hub)
	ts := httptest.NewServer(s.http.Handler)

	t.Cleanup(func() {
		ts.Close()
		s.Shutdown(context.Background())
	})

	return ts
}

func TestHealthEndpoint(t *testing.T) {
	ts := newTestServer(t)

	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	var body map[string]string
	json.NewDecoder(resp.Body).Decode(&body)
	if body["status"] != "ok" {
		t.Errorf("body = %v", body)
	}
}

func TestRoomsEndpointListsRooms(t *testing.T) {
	ts := newTestServer(t)

	resp, err := http.Get(ts.URL + "/api/rooms")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var rooms []chat.RoomInfo
	if err := json.NewDecoder(resp.Body).Decode(&rooms); err != nil {
		t.Fatal(err)
	}

	if len(rooms) != 2 || rooms[0].Name != "general" || rooms[1].Name != "tech" {
		t.Errorf("rooms = %+v", rooms)
	}
}

func TestRoomsEndpointRejectsPost(t *testing.T) {
	ts := newTestServer(t)

	resp, err := http.Post(ts.URL+"/api/rooms", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", resp.StatusCode)
	}
}

func TestCheckEndpointValidation(t *testing.T) {
	ts := newTestServer(t)

	tests := []struct {
		name  string
		query string
		want  int
	}{
		{"valid join", "username=ali&room=general", http.StatusOK},
		{"username too short", "username=a&room=general", http.StatusBadRequest},
		{"username has space", "username=al%20i&room=general", http.StatusBadRequest},
		{"unknown room", "username=ali&room=nope", http.StatusNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := http.Get(ts.URL + "/api/check?" + tc.query)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != tc.want {
				t.Errorf("status = %d, want %d", resp.StatusCode, tc.want)
			}
		})
	}
}

func TestResponsesHaveSecurityHeadersAndRequestID(t *testing.T) {
	ts := newTestServer(t)

	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
	if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options = %q", got)
	}
	if resp.Header.Get("X-Request-ID") == "" {
		t.Error("X-Request-ID header is missing")
	}
}

func TestRecovererTurnsPanicInto500(t *testing.T) {
	boom := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("something broke")
	})

	rec := httptest.NewRecorder()
	chain(boom, recoverer).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
}

func TestRateLimitMiddlewareReturns429(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := rateLimit(ratelimit.NewLimiter(0.001, 2))(ok)

	codes := make([]int, 0, 3)
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = "10.0.0.1:5555"

		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		codes = append(codes, rec.Code)
	}

	want := []int{http.StatusOK, http.StatusOK, http.StatusTooManyRequests}
	for i := range want {
		if codes[i] != want[i] {
			t.Fatalf("status codes = %v, want %v", codes, want)
		}
	}
}

func dialChat(t *testing.T, ts *httptest.Server, username, room string) *websocket.Conn {
	t.Helper()

	url := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws?username=" + username + "&room=" + room
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("websocket dial failed: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	return conn
}

// readUntil reads messages until one matches, or fails after a timeout.
func readUntil(t *testing.T, conn *websocket.Conn, match func(chat.Message) bool) chat.Message {
	t.Helper()

	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var msg chat.Message
		if err := conn.ReadJSON(&msg); err != nil {
			t.Fatalf("did not receive the expected message: %v", err)
		}
		if match(msg) {
			return msg
		}
	}
}

func TestWebSocketChatFlow(t *testing.T) {
	ts := newTestServer(t)
	conn := dialChat(t, ts, "ali", "general")

	if err := conn.WriteJSON(map[string]string{"type": "chat", "content": "hello"}); err != nil {
		t.Fatal(err)
	}

	msg := readUntil(t, conn, func(m chat.Message) bool { return m.Type == chat.TypeChat })
	if msg.Content != "hello" || msg.Username != "ali" || msg.Room != "general" {
		t.Errorf("received %+v", msg)
	}
}

func TestDuplicateUsernameIsRejected(t *testing.T) {
	ts := newTestServer(t)
	conn := dialChat(t, ts, "ali", "general")

	// The users list arrives only after the hub registered the client.
	readUntil(t, conn, func(m chat.Message) bool { return m.Type == chat.TypeUsers })

	resp, err := http.Get(ts.URL + "/api/check?username=ALI&room=general")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusConflict {
		t.Errorf("status = %d, want 409", resp.StatusCode)
	}
}