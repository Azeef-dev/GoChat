package chat

import (
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"
)

const maxHistory = 50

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

// Hub manages all rooms and routes messages between clients.
type Hub struct {
	mu         sync.RWMutex
	rooms      map[string]*Room
	register   chan *Client
	unregister chan *Client
	broadcast  chan Message
}

// NewHub creates a hub with a fixed list of rooms.
func NewHub(roomNames []string) *Hub {
	h := &Hub{
		rooms:      make(map[string]*Room),
		register:   make(chan *Client),
		unregister: make(chan *Client),
		broadcast:  make(chan Message, 256),
	}

	for _, name := range roomNames {
		h.rooms[name] = newRoom(name)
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