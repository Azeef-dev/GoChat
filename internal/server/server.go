package server

import (
	"context"
	"net/http"
	"time"

	"gochat/internal/chat"
	"gochat/internal/config"
)

// Server wraps the http server and its dependencies.
type Server struct {
	cfg  config.Config
	hub  *chat.Hub
	http *http.Server
}

// New builds a configured server.
func New(cfg config.Config, hub *chat.Hub) *Server {
	s := &Server{cfg: cfg, hub: hub}

	s.http = &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           s.routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	return s
}

// Start begins listening for requests (blocking).
func (s *Server) Start() error {
	return s.http.ListenAndServe()
}

// Shutdown stops the server gracefully.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.http.Shutdown(ctx)
}