package server

import (
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"trucker/internal/game"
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
	muestra := filepath.Join("web", "templates", "rules_muestra.html")
	sections := filepath.Join("web", "templates", "rules_sections.html")
	s.templates["room"] = template.Must(template.ParseFiles(layout, card, muestra, sections, filepath.Join("web", "templates", "room.html")))
	s.templates["admin"] = template.Must(template.ParseFiles(layout, filepath.Join("web", "templates", "admin.html")))
	s.templates["rules_from_truco"] = template.Must(template.ParseFiles(layout, muestra, filepath.Join("web", "templates", "rules_from_truco.html")))
	s.templates["rules_new"] = template.Must(template.ParseFiles(layout, muestra, sections, filepath.Join("web", "templates", "rules_new.html")))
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
		s.render(w, "name_form", map[string]any{"Next": r.URL.Query().Get("next")})
	}
}

// LoginHandler handles name submission and issues a cookie
func (s *HTTPServer) LoginHandler(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.FormValue("player_name"))
	if name == "" {
		http.Error(w, "Falta el nombre", http.StatusBadRequest)
		return
	}

	// For simple PoC, playerID is same as name or a random hash
	playerID := fmt.Sprintf("p-%x", randomToken()[:8])
	token := s.Sessions.CreateSession(playerID, name)

	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    token,
		Path:     "/",
		MaxAge:   30 * 24 * 3600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})

	// Only rooms: any other value could send the player to another site.
	next := r.FormValue("next")
	if !strings.HasPrefix(next, "/rooms/") {
		next = "/lobby"
	}
	w.Header().Set("HX-Redirect", next)
	http.Redirect(w, r, next, 200)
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

// parseRoomConfig reads room settings from a form and clamps them to sane values.
func parseRoomConfig(r *http.Request) hub.RoomConfig {
	c := hub.RoomConfig{
		Name:     strings.TrimSpace(r.FormValue("name")),
		Tempo:    r.FormValue("tempo"),
		SB:       1,
		BB:       2,
		Stack:    100,
		Capacity: 4,
	}
	if c.Name == "" {
		c.Name = "Mesa"
	}
	if c.Tempo != "fast" && c.Tempo != "slow" {
		c.Tempo = "standard"
	}
	fmt.Sscanf(r.FormValue("sb"), "%d", &c.SB)
	fmt.Sscanf(r.FormValue("bb"), "%d", &c.BB)
	fmt.Sscanf(r.FormValue("stack"), "%d", &c.Stack)
	fmt.Sscanf(r.FormValue("capacity"), "%d", &c.Capacity)
	c.SB = max(c.SB, 1)
	c.BB = max(c.BB, c.SB*2)
	c.Stack = max(c.Stack, c.BB*10)
	aggression := 100
	fmt.Sscanf(r.FormValue("aggression"), "%d", &aggression)
	c.BotAggression = float64(min(max(aggression, 10), 200)) / 100
	c.Capacity = min(max(c.Capacity, 2), game.MaxPlayers)
	return c
}

// CreateRoomHandler creates a new room and redirects
func (s *HTTPServer) CreateRoomHandler(w http.ResponseWriter, r *http.Request) {
	c := parseRoomConfig(r)

	botCount := 0
	fmt.Sscanf(r.FormValue("bot_count"), "%d", &botCount)
	botCount = min(max(botCount, 0), c.Capacity)

	variant := r.FormValue("variant")
	room := s.Hub.CreateRoom(c, variant == "muestra", variant == "no_flor")
	if botCount > 0 {
		s.Hub.SpawnBots(room.ID, botCount, "random")
	}
	http.Redirect(w, r, "/rooms/"+room.ID, http.StatusSeeOther)
}

// RoomHandler serves the game table page
func (s *HTTPServer) RoomHandler(w http.ResponseWriter, r *http.Request) {
	session, err := SessionFromCookie(r, s.Sessions)
	if err != nil {
		http.Redirect(w, r, "/?next="+url.QueryEscape(r.URL.Path), http.StatusSeeOther)
		return
	}

	roomID := r.PathValue("id")
	if roomID == "" {
		roomID = strings.TrimPrefix(r.URL.Path, "/rooms/")
		roomID = strings.Split(roomID, "/")[0]
	}

	if _, ok := s.Hub.RoomSummary(roomID); !ok {
		http.Redirect(w, r, "/lobby", http.StatusSeeOther)
		return
	}

	data := map[string]any{
		"PlayerName": session.PlayerName,
		"RoomID":     roomID,
		"IsRoom":     true,
	}

	s.render(w, "room", data)
}

// adminCard is one room in the admin list, with the error from its last action.
type adminCard struct {
	hub.RoomSummary
	Error  string
	Brains []string
}

func newAdminCard(room hub.RoomSummary, err error) adminCard {
	c := adminCard{RoomSummary: room, Brains: hub.BrainNames()}
	if err != nil {
		c.Error = err.Error()
	}
	return c
}

func (s *HTTPServer) adminCards() []adminCard {
	rooms := s.Hub.ListRooms()
	cards := make([]adminCard, len(rooms))
	for i, r := range rooms {
		cards[i] = newAdminCard(r, nil)
	}
	return cards
}

// AdminPage serves the admin UI with the latest rooms list.
func (s *HTTPServer) AdminPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, "admin", map[string]any{"Rooms": s.adminCards()})
}

// AdminRoomsHandler returns the room_list partial for HTMX polling.
func (s *HTTPServer) AdminRoomsHandler(w http.ResponseWriter, r *http.Request) {
	s.templates["admin"].ExecuteTemplate(w, "room_list", map[string]any{"Rooms": s.adminCards()})
}

// AdminDelete removes a room by ID.
func (s *HTTPServer) AdminDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.Hub.RemoveRoom(id)
	w.WriteHeader(http.StatusOK)
}

// AdminUpdate applies new settings to a room and returns its refreshed card.
func (s *HTTPServer) AdminUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	saveErr := s.Hub.ConfigureRoom(id, parseRoomConfig(r))
	room, ok := s.Hub.RoomSummary(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.templates["admin"].ExecuteTemplate(w, "room_card", newAdminCard(room, saveErr))
}

// AdminInviteBot seats one bot with the chosen brain and returns the room card.
func (s *HTTPServer) AdminInviteBot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	room, ok := s.Hub.RoomSummary(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	var err error
	if room.PlayerCount >= room.MaxPlayers {
		err = fmt.Errorf("la sala está llena")
	} else {
		s.Hub.SpawnBots(id, 1, r.FormValue("brain"))
		room, _ = s.Hub.RoomSummary(id)
	}
	s.templates["admin"].ExecuteTemplate(w, "room_card", newAdminCard(room, err))
}

// RulesHandler serves static rules pages based on the URL slug.
func (s *HTTPServer) RulesHandler(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	tmplName := "rules_" + strings.ReplaceAll(slug, "-", "_")
	s.render(w, tmplName, nil)
}
