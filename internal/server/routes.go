package server

import (
	"io/fs"
	"log"
	"net/http"
	"time"

	"gochat/web"
)

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	staticFS, err := fs.Sub(web.Static, "static")
	if err != nil {
		log.Fatal(err)
	}

	mux.Handle("/", http.FileServer(http.FS(staticFS)))
	mux.HandleFunc("/ws", s.handleWebSocket)
	mux.HandleFunc("/api/rooms", s.handleRooms)
	mux.HandleFunc("/api/check", s.handleCheck)
	mux.HandleFunc("/api/health", s.handleHealth)

	return logging(mux)
}

// logging is a simple middleware that logs every request.
func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s (%s)", r.Method, r.URL.Path, time.Since(start))
	})
}