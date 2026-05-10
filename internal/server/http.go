package server

import (
	"fmt"
	"html/template"
	"net/http"
	"path/filepath"
	"strings"

	"trucker/internal/hub"
)

type HTTPServer struct {
	Hub       *hub.Hub
	Sessions  *SessionStore
	templates map[string]*template.Template
}

func NewHTTPServer(h *hub.Hub, s *SessionStore) *HTTPServer {
	hs := &HTTPServer{
		Hub:       h,
		Sessions:  s,
		templates: make(map[string]*template.Template),
	}
	hs.loadTemplates()
	return hs
}

func (s *HTTPServer) loadTemplates() {
	layout := filepath.Join("web", "templates", "layout.html")
	card := filepath.Join("web", "templates", "card.html")
	s.templates["lobby"] = template.Must(template.ParseFiles(layout, filepath.Join("web", "templates", "lobby.html")))
	s.templates["name_form"] = template.Must(template.ParseFiles(layout, card, filepath.Join("web", "templates", "name_form.html")))
	s.templates["room"] = template.Must(template.ParseFiles(layout, card, filepath.Join("web", "templates", "room.html")))
	s.templates["admin"] = template.Must(template.ParseFiles(layout, filepath.Join("web", "templates", "admin.html")))
	s.templates["rules_from_truco"] = template.Must(template.ParseFiles(layout, filepath.Join("web", "templates", "rules_from_truco.html")))
	s.templates["rules_from_poker"] = template.Must(template.ParseFiles(layout, filepath.Join("web", "templates", "rules_from_poker.html")))
	s.templates["rules_from_poker_and_truco"] = template.Must(template.ParseFiles(layout, filepath.Join("web", "templates", "rules_from_poker_and_truco.html")))
	s.templates["rules_new"] = template.Must(template.ParseFiles(layout, filepath.Join("web", "templates", "rules_new.html")))
}

func (s *HTTPServer) render(w http.ResponseWriter, name string, data any) {
	tmpl, ok := s.templates[name]
	if !ok {
		http.Error(w, fmt.Sprintf("Template %s not found", name), http.StatusInternalServerError)
		return
	}
	err := tmpl.ExecuteTemplate(w, "layout.html", data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// IndexHandler redirects to lobby or shows name form
func (s *HTTPServer) IndexHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	_, err := SessionFromCookie(r, s.Sessions)
	if err == nil {
		http.Redirect(w, r, "/lobby", http.StatusSeeOther)
	} else {
		s.render(w, "name_form", nil)
	}
}

// LoginHandler handles name submission and issues a cookie
func (s *HTTPServer) LoginHandler(w http.ResponseWriter, r *http.Request) {
	name := r.FormValue("player_name")
	if name == "" {
		http.Error(w, "Name is required", http.StatusBadRequest)
		return
	}

	// For simple PoC, playerID is same as name or a random hash
	playerID := fmt.Sprintf("p-%x", randomToken()[:8])
	token := s.Sessions.CreateSession(playerID, name)

	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})

	w.Header().Set("HX-Redirect", "/lobby")
	http.Redirect(w, r, "/lobby", 200)
}

// LobbyHandler serves the room list
func (s *HTTPServer) LobbyHandler(w http.ResponseWriter, r *http.Request) {
	session, err := SessionFromCookie(r, s.Sessions)
	if err != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	rooms := s.Hub.ListRooms()

	data := map[string]any{
		"PlayerName": session.PlayerName,
		"Rooms":      rooms,
	}

	s.render(w, "lobby", data)
}

// LobbyRoomsHandler returns just the room list partial for HTMX polling
func (s *HTTPServer) LobbyRoomsHandler(w http.ResponseWriter, r *http.Request) {
	rooms := s.Hub.ListRooms()
	// Use the lobby template but only the room_list block if defined,
	// or just render the partial if we had one.
	// For simplicity, we just reuse the lobby template data.
	s.templates["lobby"].ExecuteTemplate(w, "room_list", map[string]any{
		"Rooms": rooms,
	})
}

// CreateRoomHandler creates a new room and redirects
func (s *HTTPServer) CreateRoomHandler(w http.ResponseWriter, r *http.Request) {
	tempo := r.FormValue("tempo")
	if tempo == "" {
		tempo = "standard"
	}

	sb, bb, stack, capacity := 10, 20, 1000, 4
	fmt.Sscanf(r.FormValue("sb"), "%d", &sb)
	fmt.Sscanf(r.FormValue("bb"), "%d", &bb)
	fmt.Sscanf(r.FormValue("stack"), "%d", &stack)
	fmt.Sscanf(r.FormValue("capacity"), "%d", &capacity)
	// Sanity guards
	if sb < 1 {
		sb = 1
	}
	if bb < sb*2 {
		bb = sb * 2
	}
	if stack < bb*10 {
		stack = bb * 10
	}

	botCount := 0
	fmt.Sscanf(r.FormValue("bot_count"), "%d", &botCount)
	if botCount < 0 {
		botCount = 0
	}
	if botCount >= capacity {
		botCount = capacity - 1
	}

	room := s.Hub.CreateRoom("Standard Room", sb, bb, stack, tempo, capacity)
	if botCount > 0 {
		s.Hub.SpawnBots(room.ID, botCount)
	}
	http.Redirect(w, r, "/rooms/"+room.ID, http.StatusSeeOther)
}

// RoomHandler serves the game table page
func (s *HTTPServer) RoomHandler(w http.ResponseWriter, r *http.Request) {
	session, err := SessionFromCookie(r, s.Sessions)
	if err != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	roomID := r.PathValue("id")
	if roomID == "" {
		roomID = strings.TrimPrefix(r.URL.Path, "/rooms/")
		roomID = strings.Split(roomID, "/")[0]
	}

	if roomID == "" || roomID == "undefined" {
		http.Error(w, "Room ID required", http.StatusBadRequest)
		return
	}

	data := map[string]any{
		"PlayerName": session.PlayerName,
		"RoomID":     roomID,
		"SB":         10,
		"BB":         20,
		"IsRoom":     true,
	}

	s.render(w, "room", data)
}

// AdminPage serves the admin UI with the latest rooms list.
func (s *HTTPServer) AdminPage(w http.ResponseWriter, r *http.Request) {
	rooms := s.Hub.ListRooms()
	s.render(w, "admin", map[string]any{
		"Rooms": rooms,
	})
}

// AdminRoomsHandler returns the room_list partial for HTMX polling (admin version with delete buttons).
func (s *HTTPServer) AdminRoomsHandler(w http.ResponseWriter, r *http.Request) {
	rooms := s.Hub.ListRooms()
	s.templates["admin"].ExecuteTemplate(w, "room_list", map[string]any{
		"Rooms": rooms,
	})
}

// AdminDelete removes a room by ID.
func (s *HTTPServer) AdminDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.Hub.RemoveRoom(id)
	w.WriteHeader(http.StatusOK)
}

// RulesHandler serves static rules pages based on the URL slug.
func (s *HTTPServer) RulesHandler(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	tmplName := "rules_" + strings.ReplaceAll(slug, "-", "_")
	s.render(w, tmplName, nil)
}
