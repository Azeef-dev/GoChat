package server

import (
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/gorilla/websocket"

	"gochat/internal/chat"
)

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{2,20}$`)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     sameOrigin,
}

// sameOrigin only allows websocket connections coming from our own site.
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}

	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return u.Host == r.Host
}

// validateJoin checks username and room, and returns an HTTP status and message.
func (s *Server) validateJoin(username, room string) (int, string) {
	if !usernamePattern.MatchString(username) {
		return http.StatusBadRequest, "Username must be 2-20 characters (letters, numbers, underscore)."
	}
	if !s.hub.RoomExists(room) {
		return http.StatusNotFound, "Room not found."
	}
	if s.hub.UsernameTaken(room, username) {
		return http.StatusConflict, "This username is already taken in this room."
	}
	return http.StatusOK, ""
}

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	username := strings.TrimSpace(q.Get("username"))
	room := strings.TrimSpace(q.Get("room"))

	if status, msg := s.validateJoin(username, room); status != http.StatusOK {
		http.Error(w, msg, status)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("websocket upgrade failed: %v", err)
		return
	}

	chat.NewClient(s.hub, conn, username, room).Run()
}

// handleCheck lets the frontend validate username/room before opening a socket.
func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	username := strings.TrimSpace(q.Get("username"))
	room := strings.TrimSpace(q.Get("room"))

	if status, msg := s.validateJoin(username, room); status != http.StatusOK {
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}

	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRooms(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.hub.Rooms())
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.hub.Stats())
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}