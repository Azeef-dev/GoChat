package chat

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
)

const (
	writeWait        = 10 * time.Second
	pongWait         = 60 * time.Second
	pingPeriod       = (pongWait * 9) / 10
	maxMessageSize   = 4096
	maxContentLength = 1000
)

// Client represents a single connected user.
type Client struct {
	hub      *Hub
	conn     *websocket.Conn
	send     chan []byte
	username string
	room     string
}

// NewClient creates a client for an upgraded websocket connection.
func NewClient(hub *Hub, conn *websocket.Conn, username, room string) *Client {
	return &Client{
		hub:      hub,
		conn:     conn,
		send:     make(chan []byte, 256),
		username: username,
		room:     room,
	}
}

// Run registers the client in the hub and starts its read/write loops.
func (c *Client) Run() {
	c.hub.register <- c
	go c.writePump()
	go c.readPump()
}

// enqueue sends a message directly to this client only.
func (c *Client) enqueue(msg Message) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}

	select {
	case c.send <- data:
	default:
	}
}

// readPump reads messages from the websocket and passes them to the hub.
func (c *Client) readPump() {
	defer func() {
		c.hub.unregister <- c
		c.conn.Close()
	}()

	c.conn.SetReadLimit(maxMessageSize)
	c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, raw, err := c.conn.ReadMessage()
		if err != nil {
			return
		}

		var in IncomingMessage
		if err := json.Unmarshal(raw, &in); err != nil {
			continue // ignore malformed payloads
		}

		switch in.Type {
		case TypeChat:
			content := strings.TrimSpace(in.Content)
			if content == "" || utf8.RuneCountInString(content) > maxContentLength {
				continue
			}

			c.hub.broadcast <- Message{
				Type:      TypeChat,
				Room:      c.room,
				Username:  c.username,
				Content:   content,
				Timestamp: time.Now(),
			}

		case TypeTyping:
			c.hub.broadcast <- Message{
				Type:      TypeTyping,
				Room:      c.room,
				Username:  c.username,
				Timestamp: time.Now(),
			}
		}
	}
}

// writePump writes messages from the send channel to the websocket
// and keeps the connection alive with pings.
func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()

	for {
		select {
		case data, ok := <-c.send:
			c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, data); err != nil {
				return
			}

		case <-ticker.C:
			c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}