package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gochat/internal/chat"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()

	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { s.Close() })

	return s
}

func message(room, user, content string, at time.Time) chat.Message {
	return chat.Message{
		Type:      chat.TypeChat,
		Room:      room,
		Username:  user,
		Content:   content,
		Timestamp: at,
	}
}

func TestSaveAndRecentKeepsOrder(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	now := time.Now()

	for i := 1; i <= 3; i++ {
		msg := message("general", "ali", fmt.Sprintf("msg %d", i), now.Add(time.Duration(i)*time.Second))
		if err := s.Save(ctx, msg); err != nil {
			t.Fatalf("save: %v", err)
		}
	}

	got, err := s.Recent(ctx, "general", 10)
	if err != nil {
		t.Fatalf("recent: %v", err)
	}

	if len(got) != 3 {
		t.Fatalf("got %d messages, want 3", len(got))
	}
	for i, m := range got {
		want := fmt.Sprintf("msg %d", i+1)
		if m.Content != want {
			t.Errorf("message %d = %q, want %q", i, m.Content, want)
		}
		if m.Type != chat.TypeChat || m.Room != "general" || m.Username != "ali" {
			t.Errorf("message %d has wrong metadata: %+v", i, m)
		}
	}
}

func TestRecentRespectsLimit(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	for i := 1; i <= 5; i++ {
		s.Save(ctx, message("general", "ali", fmt.Sprintf("msg %d", i), time.Now()))
	}

	got, err := s.Recent(ctx, "general", 2)
	if err != nil {
		t.Fatalf("recent: %v", err)
	}

	if len(got) != 2 || got[0].Content != "msg 4" || got[1].Content != "msg 5" {
		t.Fatalf("expected the last two messages in order, got %+v", got)
	}
}

func TestRoomsAreSeparate(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	s.Save(ctx, message("general", "ali", "in general", time.Now()))
	s.Save(ctx, message("tech", "sara", "in tech", time.Now()))

	got, err := s.Recent(ctx, "tech", 10)
	if err != nil {
		t.Fatalf("recent: %v", err)
	}

	if len(got) != 1 || got[0].Content != "in tech" {
		t.Fatalf("tech room returned %+v", got)
	}
}

func TestCount(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	for i := 0; i < 4; i++ {
		s.Save(ctx, message("general", "ali", "hi", time.Now()))
	}

	n, err := s.Count(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 4 {
		t.Fatalf("count = %d, want 4", n)
	}
}

func TestDeleteOlderThan(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	s.Save(ctx, message("general", "ali", "old", time.Now().Add(-48*time.Hour)))
	s.Save(ctx, message("general", "ali", "new", time.Now()))

	removed, err := s.DeleteOlderThan(ctx, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed %d messages, want 1", removed)
	}

	got, _ := s.Recent(ctx, "general", 10)
	if len(got) != 1 || got[0].Content != "new" {
		t.Fatalf("remaining messages = %+v", got)
	}
}