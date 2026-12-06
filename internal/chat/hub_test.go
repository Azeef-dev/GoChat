package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

type fakeStore struct {
	history map[string][]Message
	saved   chan Message
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		history: make(map[string][]Message),
		saved:   make(chan Message, 16),
	}
}

func (f *fakeStore) Save(_ context.Context, msg Message) error {
	f.saved <- msg
	return nil
}

func (f *fakeStore) Recent(_ context.Context, room string, _ int) ([]Message, error) {
	return f.history[room], nil
}

func newTestClient(h *Hub, name, room string) *Client {
	return &Client{
		hub:      h,
		send:     make(chan []byte, 64),
		username: name,
		room:     room,
	}
}

// drain reads everything currently waiting in the client's send queue.
func drain(c *Client) []Message {
    var msgs []Message
    for {
        select {
        case data, ok := <-c.send:
            if !ok {
                return msgs
            }
            var m Message
            if err := json.Unmarshal(data, &m); err == nil {
                msgs = append(msgs, m)
            }
        default:
            return msgs
        }
    }
}

func chatMessage(room, user, content string) Message {
	return Message{
		Type:      TypeChat,
		Room:      room,
		Username:  user,
		Content:   content,
		Timestamp: time.Now(),
	}
}

func TestRegisterSendsHistoryJoinAndUsers(t *testing.T) {
	h := NewHub([]string{"general"}, nil)
	c := newTestClient(h, "ali", "general")

	h.handleRegister(c)

	got := drain(c)
	want := []MessageType{TypeHistory, TypeSystem, TypeUsers}

	if len(got) != len(want) {
		t.Fatalf("got %d messages, want %d", len(got), len(want))
	}
	for i, typ := range want {
		if got[i].Type != typ {
			t.Errorf("message %d has type %q, want %q", i, got[i].Type, typ)
		}
	}
	if users := got[2].Users; len(users) != 1 || users[0] != "ali" {
		t.Errorf("users list = %v, want [ali]", users)
	}
}

func TestRegisterUnknownRoomClosesClient(t *testing.T) {
	h := NewHub([]string{"general"}, nil)
	c := newTestClient(h, "ali", "does-not-exist")

	h.handleRegister(c)

	if _, open := <-c.send; open {
		t.Fatal("client channel should be closed for an unknown room")
	}
}

func TestUsernameTakenIsCaseInsensitive(t *testing.T) {
	h := NewHub([]string{"general", "tech"}, nil)
	h.handleRegister(newTestClient(h, "Ali", "general"))

	if !h.UsernameTaken("general", "ali") {
		t.Error("ali should be taken in general")
	}
	if h.UsernameTaken("tech", "ali") {
		t.Error("ali should be free in tech")
	}
	if h.UsernameTaken("general", "sara") {
		t.Error("sara should be free in general")
	}
}

func TestHistoryKeepsOnlyLastFifty(t *testing.T) {
	h := NewHub([]string{"general"}, nil)

	for i := 0; i < 60; i++ {
		h.handleBroadcast(chatMessage("general", "ali", fmt.Sprintf("msg %d", i)))
	}

	history := h.rooms["general"].history
	if len(history) != maxHistory {
		t.Fatalf("history has %d messages, want %d", len(history), maxHistory)
	}
	if history[0].Content != "msg 10" || history[len(history)-1].Content != "msg 59" {
		t.Errorf("history range is %q .. %q", history[0].Content, history[len(history)-1].Content)
	}
}

func TestBroadcastStaysInsideRoom(t *testing.T) {
	h := NewHub([]string{"general", "tech"}, nil)
	a := newTestClient(h, "ali", "general")
	b := newTestClient(h, "sara", "tech")

	h.handleRegister(a)
	h.handleRegister(b)
	drain(a)
	drain(b)

	h.handleBroadcast(chatMessage("general", "ali", "hello"))

	if got := drain(a); len(got) != 1 || got[0].Content != "hello" {
		t.Errorf("ali received %+v, want exactly the hello message", got)
	}
	if got := drain(b); len(got) != 0 {
		t.Errorf("sara is in another room but received %+v", got)
	}
}

func TestUnregisterNotifiesOthers(t *testing.T) {
	h := NewHub([]string{"general"}, nil)
	a := newTestClient(h, "ali", "general")
	b := newTestClient(h, "sara", "general")

	h.handleRegister(a)
	h.handleRegister(b)
	drain(a)
	drain(b)

	h.handleUnregister(a)

	got := drain(b)
	if len(got) != 2 {
		t.Fatalf("sara received %d messages, want 2 (left + users)", len(got))
	}
	if got[0].Type != TypeSystem || got[0].Content != "ali left the room" {
		t.Errorf("first message = %+v", got[0])
	}
	if len(got[1].Users) != 1 || got[1].Users[0] != "sara" {
		t.Errorf("users after leave = %v, want [sara]", got[1].Users)
	}

	drain(a)
	if _, open := <-a.send; open {
		t.Error("ali's channel should be closed after leaving")
	}
}

func TestSlowClientIsDropped(t *testing.T) {
	h := NewHub([]string{"general"}, nil)

	// Buffer of 1: the history message fills it, the next message overflows it.
	slow := &Client{hub: h, send: make(chan []byte, 1), username: "slow", room: "general"}

	h.handleRegister(slow)

	if _, still := h.rooms["general"].clients[slow]; still {
		t.Fatal("slow client should have been removed from the room")
	}

	// Unregistering an already removed client must not panic (double close).
	h.handleUnregister(slow)
}

func TestStatsCountsUsersAndMessages(t *testing.T) {
	h := NewHub([]string{"general", "tech"}, nil)
	h.handleRegister(newTestClient(h, "ali", "general"))

	for i := 0; i < 3; i++ {
		h.handleBroadcast(chatMessage("general", "ali", "hi"))
	}

	stats := h.Stats()
	if stats.Rooms != 2 || stats.OnlineUsers != 1 || stats.MessagesSent != 3 {
		t.Errorf("unexpected stats: %+v", stats)
	}
}

func TestHubLoadsHistoryFromStore(t *testing.T) {
	fs := newFakeStore()
	fs.history["general"] = []Message{
		chatMessage("general", "ali", "old one"),
		chatMessage("general", "sara", "old two"),
	}

	h := NewHub([]string{"general"}, fs)
	c := newTestClient(h, "omar", "general")
	h.handleRegister(c)

	got := drain(c)
	if len(got) == 0 || got[0].Type != TypeHistory {
		t.Fatalf("first message should be history, got %+v", got)
	}
	if len(got[0].History) != 2 || got[0].History[0].Content != "old one" {
		t.Errorf("history = %+v", got[0].History)
	}
}

func TestOnlyChatMessagesArePersisted(t *testing.T) {
	fs := newFakeStore()
	h := NewHub([]string{"general"}, fs)

	h.handleBroadcast(Message{Type: TypeTyping, Room: "general", Username: "ali", Timestamp: time.Now()})
	h.handleBroadcast(chatMessage("general", "ali", "hello"))

	select {
	case saved := <-fs.saved:
		if saved.Type != TypeChat || saved.Content != "hello" {
			t.Errorf("saved %+v, want the chat message", saved)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("chat message was not saved")
	}
}