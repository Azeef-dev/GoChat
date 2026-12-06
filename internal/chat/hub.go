package chat

import (
	"context"
	"encoding/json"
	"log"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxHistory       = 50
	persistQueueSize = 256
	loadTimeout      = 5 * time.Second
	saveTimeout      = 3 * time.Second
)

// MessageStore is anything that can keep chat messages (for example SQLite).
// The hub only knows this interface, so tests can use a fake store.
type MessageStore interface {
	Save(ctx context.Context, msg Message) error
	Recent(ctx context.Context, room string, limit int) ([]Message, error)
}

// Room keeps the connected clients and recent history of a chat room.
type Room struct {
	name    string
	clients map[*Client]struct{}
	history []Message
}

func newRoom(name string) *Room {
	return &Room{
		name:    name,
		clients: make(map[*Client]struct{}),
	}
}

// RoomInfo is the public information about a room (used by the REST API).
type RoomInfo struct {
	Name  string `json:"name"`
	Users int    `json:"users"`
}

// Stats is a small snapshot of the server state (used by /api/stats).
type Stats struct {
	Uptime       string `json:"uptime"`
	Rooms        int    `json:"rooms"`
	OnlineUsers  int    `json:"online_users"`
	MessagesSent int64  `json:"messages_sent"`
}

// Hub manages all rooms and routes messages between clients.
type Hub struct {
	mu         sync.RWMutex
	rooms      map[string]*Room
	register   chan *Client
	unregister chan *Client
	broadcast  chan Message

	store        MessageStore
	persist      chan Message
	startedAt    time.Time
	messagesSent atomic.Int64
}

// NewHub creates a hub with a fixed list of rooms.
// The store is optional: pass nil to keep everything in memory only.
func NewHub(roomNames []string, store MessageStore) *Hub {
	h := &Hub{
		rooms:      make(map[string]*Room),
		register:   make(chan *Client),
		unregister: make(chan *Client),
		broadcast:  make(chan Message, 256),
		store:      store,
		startedAt:  time.Now(),
	}

	for _, name := range roomNames {
		room := newRoom(name)

		if store != nil {
			ctx, cancel := context.WithTimeout(context.Background(), loadTimeout)
			history, err := store.Recent(ctx, name, maxHistory)
			cancel()

			if err != nil {
				log.Printf("could not load history for room %q: %v", name, err)
			} else {
				room.history = history
			}
		}

		h.rooms[name] = room
	}

	if store != nil {
		h.persist = make(chan Message, persistQueueSize)
		go h.persistLoop()
	}

	return h
}

// Run is the hub's event loop. Start it in its own goroutine.
func (h *Hub) Run() {
	for {
		select {
		case client := <-h.register:
			h.handleRegister(client)
		case client := <-h.unregister:
			h.handleUnregister(client)
		case msg := <-h.broadcast:
			h.handleBroadcast(msg)
		}
	}
}

// persistLoop saves messages in the background so a slow disk never blocks the chat.
func (h *Hub) persistLoop() {
	for msg := range h.persist {
		ctx, cancel := context.WithTimeout(context.Background(), saveTimeout)
		if err := h.store.Save(ctx, msg); err != nil {
			log.Printf("could not save message: %v", err)
		}
		cancel()
	}
}

func (h *Hub) enqueuePersist(msg Message) {
	if h.persist == nil {
		return
	}

	select {
	case h.persist <- msg:
	default:
		log.Printf("save queue is full, message from %q was not stored", msg.Username)
	}
}

// RoomExists reports whether a room is available.
func (h *Hub) RoomExists(name string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()

	_, ok := h.rooms[name]
	return ok
}

// UsernameTaken reports whether a username is already used inside a room.
func (h *Hub) UsernameTaken(roomName, username string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()

	room, ok := h.rooms[roomName]
	if !ok {
		return false
	}

	for c := range room.clients {
		if strings.EqualFold(c.username, username) {
			return true
		}
	}
	return false
}

// Rooms returns all rooms with their current online user count.
func (h *Hub) Rooms() []RoomInfo {
	h.mu.RLock()
	defer h.mu.RUnlock()

	list := make([]RoomInfo, 0, len(h.rooms))
	for _, room := range h.rooms {
		list = append(list, RoomInfo{Name: room.name, Users: len(room.clients)})
	}

	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

// Stats returns a snapshot of uptime, online users and sent messages.
func (h *Hub) Stats() Stats {
	h.mu.RLock()
	defer h.mu.RUnlock()

	online := 0
	for _, room := range h.rooms {
		online += len(room.clients)
	}

	return Stats{
		Uptime:       time.Since(h.startedAt).Round(time.Second).String(),
		Rooms:        len(h.rooms),
		OnlineUsers:  online,
		MessagesSent: h.messagesSent.Load(),
	}
}

func (h *Hub) handleRegister(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	room, ok := h.rooms[c.room]
	if !ok {
		close(c.send)
		return
	}

	room.clients[c] = struct{}{}

	// Send recent history only to the user who just joined.
	c.enqueue(Message{
		Type:      TypeHistory,
		Room:      room.name,
		History:   append([]Message(nil), room.history...),
		Timestamp: time.Now(),
	})

	h.sendToRoom(room, systemMessage(room.name, c.username+" joined the room"))
	h.sendUsers(room)
}

func (h *Hub) handleUnregister(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	room, ok := h.rooms[c.room]
	if !ok {
		return
	}

	// The client may already have been removed (for example a slow client).
	if _, exists := room.clients[c]; !exists {
		return
	}

	delete(room.clients, c)
	close(c.send)

	h.sendToRoom(room, systemMessage(room.name, c.username+" left the room"))
	h.sendUsers(room)
}

func (h *Hub) handleBroadcast(msg Message) {
	h.mu.Lock()
	defer h.mu.Unlock()

	room, ok := h.rooms[msg.Room]
	if !ok {
		return
	}

	if msg.Type == TypeChat {
		room.history = append(room.history, msg)
		if len(room.history) > maxHistory {
			room.history = room.history[len(room.history)-maxHistory:]
		}

		h.messagesSent.Add(1)
		h.enqueuePersist(msg)
	}

	h.sendToRoom(room, msg)
}

// sendToRoom delivers a message to every client in the room.
// The caller must hold the write lock.
func (h *Hub) sendToRoom(room *Room, msg Message) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}

	for c := range room.clients {
		select {
		case c.send <- data:
		default:
			// Client is too slow, drop it so it can not block everyone else.
			delete(room.clients, c)
			close(c.send)
		}
	}
}

// sendUsers broadcasts the current online users list of the room.
// The caller must hold the write lock.
func (h *Hub) sendUsers(room *Room) {
	users := make([]string, 0, len(room.clients))
	for c := range room.clients {
		users = append(users, c.username)
	}
	sort.Strings(users)

	h.sendToRoom(room, Message{
		Type:      TypeUsers,
		Room:      room.name,
		Users:     users,
		Timestamp: time.Now(),
	})
}