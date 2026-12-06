package server

import (
	"io/fs"
	"log"
	"net/http"

	"gochat/web"
)

func (s *Server) routes() http.Handler {
	staticFS, err := fs.Sub(web.Static, "static")
	if err != nil {
		log.Fatal(err)
	}

	limited := rateLimit(s.limiter)

	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(staticFS)))
	mux.Handle("/ws", limited(http.HandlerFunc(s.handleWebSocket)))
	mux.Handle("/api/rooms", limited(http.HandlerFunc(s.handleRooms)))
	mux.Handle("/api/check", limited(http.HandlerFunc(s.handleCheck)))
	mux.Handle("/api/stats", limited(http.HandlerFunc(s.handleStats)))
	mux.Handle("/api/health", http.HandlerFunc(s.handleHealth))

	return chain(mux, requestID, logging, recoverer, securityHeaders)
}