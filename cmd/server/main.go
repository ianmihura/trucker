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
	"trucker/internal/store"
)

// localDatabase is the one in docker-compose.yml.
const localDatabase = "postgres://trucker:trucker@localhost:5433/trucker"

func main() {
	level := slog.LevelInfo
	if v := os.Getenv("LOG_LEVEL"); v != "" {
		_ = level.UnmarshalText([]byte(v))
	}
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	url := os.Getenv("DATABASE_URL")
	if url == "" {
		url = localDatabase
		slog.Info("DATABASE_URL is not set, using the local database")
	}
	st, err := store.Open(context.Background(), url)
	if err != nil {
		slog.Error("database failed", "error", err)
		os.Exit(1)
	}
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		return // Open already did it
	}

	h := hub.NewHub(st)
	if err := h.Recover(context.Background()); err != nil {
		slog.Error("recovering rooms failed", "error", err)
		os.Exit(1)
	}
	hs := server.NewHTTPServer(h, st)
	ws := server.NewWSServer(h, st)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", hs.IndexHandler)
	mux.HandleFunc("POST /login", hs.LoginHandler)
	mux.HandleFunc("POST /signup", hs.SignupHandler)
	mux.HandleFunc("POST /guest", hs.GuestHandler)
	mux.HandleFunc("POST /logout", hs.LogoutHandler)
	mux.HandleFunc("GET /lobby", hs.WithUser(hs.LobbyHandler))
	mux.HandleFunc("GET /lobby/rooms", hs.LobbyRoomsHandler)
	mux.HandleFunc("POST /rooms", hs.WithUser(hs.CreateRoomHandler))
	mux.HandleFunc("GET /rooms/{id}", hs.WithUser(hs.RoomHandler))
	staticFS := http.StripPrefix("/static/", http.FileServer(http.Dir("web/static")))
	mux.Handle("GET /static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		staticFS.ServeHTTP(w, r)
	}))
	mux.HandleFunc("GET /ws", ws.WSHandler)
	mux.HandleFunc("GET /admin", hs.WithAdmin(hs.AdminPage))
	mux.HandleFunc("GET /admin/rooms", hs.WithAdmin(hs.AdminRoomsHandler))
	mux.HandleFunc("POST /admin/rooms/{id}", hs.WithAdmin(hs.AdminUpdate))
	mux.HandleFunc("POST /admin/rooms/{id}/bots", hs.WithAdmin(hs.AdminInviteBot))
	mux.HandleFunc("DELETE /admin/rooms/{id}/delete", hs.WithAdmin(hs.AdminDelete))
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

	// Time to finish the current requests and save the rooms.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("Server forced to shutdown", "error", err)
	}

	h.Stop()
	st.Close(ctx)

	slog.Info("Server exiting")
}
