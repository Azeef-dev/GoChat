package store

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	_ "modernc.org/sqlite"

	"gochat/internal/chat"
)

// Store saves and loads chat messages using SQLite.
type Store struct {
	db *sql.DB
}

// Compile-time check that Store satisfies the interface the hub expects.
var _ chat.MessageStore = (*Store)(nil)

// Open opens (or creates) the database file and prepares the tables.
// Use ":memory:" for a temporary database (handy in tests).
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	// SQLite handles one writer at a time, one connection keeps things simple.
	db.SetMaxOpenConns(1)

	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}

	return s, nil
}

func (s *Store) migrate(ctx context.Context) error {
	const schema = `
CREATE TABLE IF NOT EXISTS messages (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	room       TEXT    NOT NULL,
	username   TEXT    NOT NULL,
	content    TEXT    NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_messages_room_id ON messages (room, id);
`
	if _, err := s.db.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}
	return nil
}

// Save stores one chat message.
func (s *Store) Save(ctx context.Context, msg chat.Message) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO messages (room, username, content, created_at) VALUES (?, ?, ?, ?)`,
		msg.Room, msg.Username, msg.Content, msg.Timestamp.UnixMilli(),
	)
	if err != nil {
		return fmt.Errorf("save message: %w", err)
	}
	return nil
}

// Recent returns the latest messages of a room, oldest first.
func (s *Store) Recent(ctx context.Context, room string, limit int) ([]chat.Message, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT username, content, created_at FROM messages WHERE room = ? ORDER BY id DESC LIMIT ?`,
		room, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("load messages: %w", err)
	}
	defer rows.Close()

	var msgs []chat.Message
	for rows.Next() {
		var (
			username string
			content  string
			millis   int64
		)
		if err := rows.Scan(&username, &content, &millis); err != nil {
			return nil, fmt.Errorf("read message row: %w", err)
		}

		msgs = append(msgs, chat.Message{
			Type:      chat.TypeChat,
			Room:      room,
			Username:  username,
			Content:   content,
			Timestamp: time.UnixMilli(millis),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate messages: %w", err)
	}

	// The query returned newest first, flip it so the chat reads top to bottom.
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}

	return msgs, nil
}

// Count returns the total number of saved messages.
func (s *Store) Count(ctx context.Context) (int64, error) {
	var n int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count messages: %w", err)
	}
	return n, nil
}

// DeleteOlderThan removes messages created before cutoff and returns how many were removed.
func (s *Store) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM messages WHERE created_at < ?`, cutoff.UnixMilli(),
	)
	if err != nil {
		return 0, fmt.Errorf("delete old messages: %w", err)
	}
	return res.RowsAffected()
}

// RunRetention deletes messages older than maxAge every "every" until ctx is cancelled.
func (s *Store) RunRetention(ctx context.Context, every, maxAge time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			n, err := s.DeleteOlderThan(ctx, time.Now().Add(-maxAge))
			if err != nil {
				log.Printf("retention cleanup failed: %v", err)
				continue
			}
			if n > 0 {
				log.Printf("retention cleanup removed %d old messages", n)
			}
		}
	}
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}