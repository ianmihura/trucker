package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"trucker/internal/hub"
	"trucker/internal/server"
)

func main() {
	level := slog.LevelInfo
	if v := os.Getenv("LOG_LEVEL"); v != "" {
		_ = level.UnmarshalText([]byte(v))
	}
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	h := hub.NewHub()
	ss := server.NewSessionStore()

	hs := server.NewHTTPServer(h, ss)
	ws := server.NewWSServer(h, ss)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", hs.IndexHandler)
	mux.HandleFunc("POST /session", hs.LoginHandler)
	mux.HandleFunc("GET /lobby", hs.LobbyHandler)
	mux.HandleFunc("GET /lobby/rooms", hs.LobbyRoomsHandler)
	mux.HandleFunc("POST /rooms", hs.CreateRoomHandler)
	mux.HandleFunc("GET /rooms/{id}", hs.RoomHandler)
	staticFS := http.StripPrefix("/static/", http.FileServer(http.Dir("web/static")))
	mux.Handle("GET /static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		staticFS.ServeHTTP(w, r)
	}))
	mux.HandleFunc("GET /ws", ws.WSHandler)
	mux.HandleFunc("GET /admin", hs.AdminPage)
	mux.HandleFunc("GET /admin/rooms", hs.AdminRoomsHandler)
	mux.HandleFunc("POST /admin/rooms/{id}", hs.AdminUpdate)
	mux.HandleFunc("POST /admin/rooms/{id}/bots", hs.AdminInviteBot)
	mux.HandleFunc("DELETE /admin/rooms/{id}/delete", hs.AdminDelete)
	mux.HandleFunc("GET /rules/{slug}", hs.RulesHandler)
	mux.HandleFunc("GET /healthz", hs.HealthzHandler)

	addr := ":5656"
	srv := &http.Server{
		Addr:    addr,
		Handler: mux,
	}

	// Server run goroutine
	go func() {
		slog.Info("Trucker server starting", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()

	// Wait for interrupt signal to gracefully shut down the server
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	slog.Info("Shutting down server...")

	// The context is used to inform the server it has 5 seconds to finish
	// the request it is currently handling
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("Server forced to shutdown", "error", err)
	}

	slog.Info("Server exiting")
}
