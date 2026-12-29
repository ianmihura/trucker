package server

import (
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"trucker/internal/hub"
)

func login(s *HTTPServer, name, next string) *httptest.ResponseRecorder {
	form := url.Values{"player_name": {name}, "next": {next}}
	r := httptest.NewRequest("POST", "/session", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.LoginHandler(w, r)
	return w
}

func TestRoomLinkSurvivesLogin(t *testing.T) {
	os.Chdir("../..") // templates load from the repo root
	s := NewHTTPServer(hub.NewHub(), NewSessionStore())
	room := s.Hub.CreateRoom(hub.RoomConfig{SB: 10, BB: 20, Stack: 1000, Capacity: 2}, false, false)
	defer room.Stop()
	path := "/rooms/" + room.ID

	w := httptest.NewRecorder()
	s.RoomHandler(w, httptest.NewRequest("GET", path, nil))
	if got, want := w.Header().Get("Location"), "/?next="+url.QueryEscape(path); got != want {
		t.Fatalf("without a name: sent to %q, want %q", got, want)
	}

	for next, want := range map[string]string{path: path, "": "/lobby", "https://evil.example": "/lobby", "//evil.example": "/lobby"} {
		if got := login(s, "Ana", next).Header().Get("HX-Redirect"); got != want {
			t.Errorf("next %q: sent to %q, want %q", next, got, want)
		}
	}
	if w := login(s, "   ", ""); w.Code != 400 {
		t.Errorf("a blank name got %d", w.Code)
	}

	r := httptest.NewRequest("GET", "/rooms/no-existe", nil)
	r.AddCookie(login(s, "Ana", "").Result().Cookies()[0])
	w = httptest.NewRecorder()
	s.RoomHandler(w, r)
	if got := w.Header().Get("Location"); got != "/lobby" {
		t.Errorf("missing room: sent to %q", got)
	}
}
