package chat

import "time"

// MessageType describes what kind of message is travelling over the socket.
type MessageType string

const (
	TypeChat    MessageType = "chat"
	TypeSystem  MessageType = "system"
	TypeUsers   MessageType = "users"
	TypeTyping  MessageType = "typing"
	TypeHistory MessageType = "history"
)

// Message is the payload sent from the server to clients.
type Message struct {
	Type      MessageType `json:"type"`
	Room      string      `json:"room,omitempty"`
	Username  string      `json:"username,omitempty"`
	Content   string      `json:"content,omitempty"`
	Users     []string    `json:"users,omitempty"`
	History   []Message   `json:"history,omitempty"`
	Timestamp time.Time   `json:"timestamp"`
}

// IncomingMessage is the payload sent from a client to the server.
type IncomingMessage struct {
	Type    MessageType `json:"type"`
	Content string      `json:"content"`
}

func systemMessage(room, content string) Message {
	return Message{
		Type:      TypeSystem,
		Room:      room,
		Content:   content,
		Timestamp: time.Now(),
	}
}