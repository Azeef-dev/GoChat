package server

import (
	"context"
	"net/http"
	"time"

	"gochat/internal/chat"
	"gochat/internal/config"
	"gochat/internal/ratelimit"
)

// Server wraps the http server and its dependencies.
type Server struct {
	cfg            config.Config
	hub            *chat.Hub
	http           *http.Server
	limiter        *ratelimit.Limiter
	stopBackground context.CancelFunc
}

// New builds a configured server.
func New(cfg config.Config, hub *chat.Hub) *Server {
	ctx, cancel := context.WithCancel(context.Background())

	s := &Server{
		cfg:            cfg,
		hub:            hub,
		limiter:        ratelimit.NewLimiter(10, 40),
		stopBackground: cancel,
	}

	go s.limiter.RunCleanup(ctx, time.Minute, 5*time.Minute)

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
	s.stopBackground()
	return s.http.Shutdown(ctx)
}