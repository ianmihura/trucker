package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"trucker/internal/hub"
	"trucker/internal/store"
	"trucker/internal/storetest"
)

func TestMain(m *testing.M) {
	os.Chdir("../..") // templates load from the repo root
	os.Exit(m.Run())
}

func post(h http.HandlerFunc, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func account(name, password, next string) url.Values {
	return url.Values{"username": {name}, "password": {password}, "next": {next}}
}

func get(h http.HandlerFunc, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func TestSignupAndLogin(t *testing.T) {
	t.Parallel()
	s := NewHTTPServer(hub.NewHub(nil), storetest.Open(t))

	for name, want := range map[string]int{"an": 400, "ana maria": 400, "<b>ana</b>": 400, strings.Repeat("a", 21): 400, "Añá_1": 303} {
		if w := post(s.SignupHandler, account(name, "contraseña", "")); w.Code != want {
			t.Errorf("signup %q got %d, want %d", name, w.Code, want)
		}
	}
	for password, want := range map[string]int{"1234567": 400, strings.Repeat("x", 73): 400, strings.Repeat("x", 72): 303} {
		if w := post(s.SignupHandler, account("largo", password, "")); w.Code != want {
			t.Errorf("a password of %d got %d, want %d", len(password), w.Code, want)
		}
	}

	w := post(s.SignupHandler, account("Ana", "contraseña", ""))
	cookie := w.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie %+v", cookie)
	}
	if w := post(s.SignupHandler, account("ANA", "contraseña", "")); w.Code != 409 || !strings.Contains(w.Body.String(), "ya existe") {
		t.Errorf("a taken name got %d", w.Code)
	}

	lobby := s.WithUser(s.LobbyHandler)
	if w := get(lobby, "/lobby", cookie); w.Code != 200 || !strings.Contains(w.Body.String(), "Mesa de Ana") {
		t.Errorf("lobby got %d", w.Code)
	}
	if w := get(lobby, "/lobby", &http.Cookie{Name: "session", Value: "nope"}); w.Code != 303 {
		t.Errorf("lobby with a wrong token got %d", w.Code)
	}

	for _, c := range []struct{ name, password string }{{"Ana", "otra cosa"}, {"nadie", "contraseña"}, {"", ""}} {
		if w := post(s.LoginHandler, account(c.name, c.password, "")); w.Code != 401 || len(w.Result().Cookies()) != 0 {
			t.Errorf("login %+v got %d", c, w.Code)
		}
	}
	w = post(s.LoginHandler, account(" ana ", "contraseña", ""))
	if w.Code != 303 {
		t.Fatalf("login got %d", w.Code)
	}
	if w := get(lobby, "/lobby", cookie); w.Code != 303 {
		t.Errorf("the old session still works: %d", w.Code)
	}

	cookie = w.Result().Cookies()[0]
	r := httptest.NewRequest("POST", "/logout", nil)
	r.AddCookie(cookie)
	s.LogoutHandler(httptest.NewRecorder(), r)
	if w := get(lobby, "/lobby", cookie); w.Code != 303 {
		t.Errorf("the session works after logout: %d", w.Code)
	}
}

func TestGuest(t *testing.T) {
	t.Parallel()
	s := NewHTTPServer(hub.NewHub(nil), storetest.Open(t))
	guest := func(name, next string) *httptest.ResponseRecorder {
		return post(s.GuestHandler, url.Values{"name": {name}, "next": {next}})
	}

	for _, name := range []string{"", "  ", strings.Repeat("ñ", 21)} {
		if w := guest(name, ""); w.Code != 400 || len(w.Result().Cookies()) != 0 {
			t.Errorf("name %q got %d", name, w.Code)
		}
	}

	// Two guests can share a name, but not a seat.
	ids := map[string]bool{}
	var cookie *http.Cookie
	for range 2 {
		w := guest(" Ana María ", "/rooms/x")
		if got := w.Header().Get("Location"); w.Code != 303 || got != "/rooms/x" {
			t.Fatalf("got %d, sent to %q", w.Code, got)
		}
		cookie = w.Result().Cookies()[0]
		user, err := s.Store.UserBySession(context.Background(), cookie.Value)
		if err != nil || user.Username != "Ana María" || user.IsAdmin {
			t.Errorf("user %+v, %v", user, err)
		}
		ids[user.ID] = true
	}
	if len(ids) != 2 {
		t.Errorf("guests share an id: %v", ids)
	}

	if w := get(s.WithUser(s.LobbyHandler), "/lobby", cookie); w.Code != 200 {
		t.Errorf("lobby got %d", w.Code)
	}
	if w := get(s.WithAdmin(s.AdminPage), "/admin", cookie); w.Code != 403 {
		t.Errorf("admin got %d", w.Code)
	}
}

func TestAdminOnly(t *testing.T) {
	t.Parallel()
	url := storetest.URL(t)
	s := NewHTTPServer(hub.NewHub(nil), storetest.OpenURL(t, url))
	admin := s.WithAdmin(s.AdminPage)

	if w := get(admin, "/admin"); w.Code != 303 {
		t.Errorf("a visitor got %d", w.Code)
	}
	cookie := post(s.SignupHandler, account("jefa", "contraseña", "")).Result().Cookies()[0]
	if w := get(admin, "/admin", cookie); w.Code != 403 {
		t.Errorf("a player got %d", w.Code)
	}
	storetest.Exec(t, url, `UPDATE users SET is_admin = true WHERE username = 'jefa'`)
	if w := get(admin, "/admin", cookie); w.Code != 200 {
		t.Errorf("an admin got %d", w.Code)
	}
}

func TestRoomLinkSurvivesLogin(t *testing.T) {
	t.Parallel()
	s := NewHTTPServer(hub.NewHub(nil), storetest.Open(t))
	room := s.Hub.CreateRoom(hub.RoomConfig{SB: 10, BB: 20, Stack: 1000, Capacity: 2}, false, false)
	defer room.Stop()
	path := "/rooms/" + room.ID
	handler := s.WithUser(s.RoomHandler)

	if got, want := get(handler, path).Header().Get("Location"), "/?next="+url.QueryEscape(path); got != want {
		t.Fatalf("without a session: sent to %q, want %q", got, want)
	}

	post(s.SignupHandler, account("Ana", "contraseña", ""))
	var cookie *http.Cookie
	for next, want := range map[string]string{path: path, "/admin": "/admin", "": "/lobby", "https://evil.example": "/lobby", "//evil.example": "/lobby"} {
		w := post(s.LoginHandler, account("Ana", "contraseña", next))
		if got := w.Header().Get("Location"); got != want {
			t.Errorf("next %q: sent to %q, want %q", next, got, want)
		}
		cookie = w.Result().Cookies()[0]
	}

	if w := get(handler, path, cookie); w.Code != 200 {
		t.Errorf("the room got %d", w.Code)
	}
	if got := get(handler, "/rooms/no-existe", cookie).Header().Get("Location"); got != "/lobby" {
		t.Errorf("missing room: sent to %q", got)
	}
}

func TestDatabaseDownIsNotALogout(t *testing.T) {
	t.Parallel()
	st := storetest.Open(t)
	s := NewHTTPServer(hub.NewHub(nil), st)
	st.Close(context.Background())
	if w := get(s.WithUser(func(http.ResponseWriter, *http.Request, store.User) {}), "/lobby", &http.Cookie{Name: "session", Value: "x"}); w.Code != 503 {
		t.Errorf("got %d, want 503", w.Code)
	}
}
