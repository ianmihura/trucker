package server

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"trucker/internal/store"
)

const sessionCookie = "session"

var validUsername = regexp.MustCompile(`^[\p{L}\p{N}_.-]{3,20}$`)

// loginForm is the login page: what the user typed and what was wrong with it.
type loginForm struct {
	Next     string
	Username string
	Error    string

	PlayerName string // the layout reads these two on every page
	IsRoom     bool
}

// userFromCookie returns the logged-in user, or store.ErrNoSession.
func userFromCookie(r *http.Request, s *store.Store) (store.User, error) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return store.User{}, store.ErrNoSession
	}
	user, err := s.UserBySession(r.Context(), cookie.Value)
	if err != nil && !errors.Is(err, store.ErrNoSession) {
		slog.Error("reading session failed", "error", err)
	}
	return user, err
}

type userHandler func(http.ResponseWriter, *http.Request, store.User)

// WithUser sends visitors without a session to the login page.
func (s *HTTPServer) WithUser(next userHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := userFromCookie(r, s.Store)
		if errors.Is(err, store.ErrNoSession) {
			http.Redirect(w, r, "/?next="+url.QueryEscape(r.URL.Path), http.StatusSeeOther)
			return
		}
		if err != nil {
			http.Error(w, "No pudimos leer tu sesión. Probá de nuevo.", http.StatusServiceUnavailable)
			return
		}
		next(w, r, user)
	}
}

// WithAdmin lets only admins through.
func (s *HTTPServer) WithAdmin(next userHandler) http.HandlerFunc {
	return s.WithUser(func(w http.ResponseWriter, r *http.Request, user store.User) {
		if !user.IsAdmin {
			http.Error(w, "Solo para administradores", http.StatusForbidden)
			return
		}
		next(w, r, user)
	})
}

// SignupHandler creates a user and logs them in.
func (s *HTTPServer) SignupHandler(w http.ResponseWriter, r *http.Request) {
	form, password := readLogin(r)
	switch {
	case !validUsername.MatchString(form.Username):
		form.Error = "El usuario tiene que tener entre 3 y 20 letras, números, puntos o guiones."
	case len(password) < 8:
		form.Error = "La contraseña tiene que tener al menos 8 caracteres."
	case len(password) > 72:
		form.Error = "La contraseña es demasiado larga."
	}
	if form.Error != "" {
		s.loginError(w, form, http.StatusBadRequest)
		return
	}
	user, err := s.Store.CreateUser(r.Context(), form.Username, password)
	if errors.Is(err, store.ErrUsernameTaken) {
		form.Error = "Ese usuario ya existe."
		s.loginError(w, form, http.StatusConflict)
		return
	}
	s.startSession(w, r, form, user, err)
}

// LoginHandler checks the password and logs the user in.
func (s *HTTPServer) LoginHandler(w http.ResponseWriter, r *http.Request) {
	form, password := readLogin(r)
	user, err := s.Store.CheckPassword(r.Context(), form.Username, password)
	if errors.Is(err, store.ErrBadLogin) {
		form.Error = "Usuario o contraseña incorrectos."
		s.loginError(w, form, http.StatusUnauthorized)
		return
	}
	s.startSession(w, r, form, user, err)
}

// GuestHandler lets a visitor play with only a name.
func (s *HTTPServer) GuestHandler(w http.ResponseWriter, r *http.Request) {
	form := loginForm{Next: r.PostFormValue("next")}
	name := strings.TrimSpace(r.PostFormValue("name"))
	if name == "" || utf8.RuneCountInString(name) > 20 {
		form.Error = "Escribí un nombre de hasta 20 caracteres."
		s.loginError(w, form, http.StatusBadRequest)
		return
	}
	token, err := s.Store.CreateGuestSession(r.Context(), name)
	s.setSession(w, r, form, token, err)
}

// LogoutHandler ends the session.
func (s *HTTPServer) LogoutHandler(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		if err := s.Store.DeleteSession(r.Context(), cookie.Value); err != nil {
			slog.Error("logout failed", "error", err)
			http.Error(w, "No pudimos cerrar la sesión. Probá de nuevo.", http.StatusServiceUnavailable)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", MaxAge: -1})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func readLogin(r *http.Request) (loginForm, string) {
	return loginForm{
		Next:     r.PostFormValue("next"),
		Username: strings.TrimSpace(r.PostFormValue("username")),
	}, r.PostFormValue("password")
}

func (s *HTTPServer) loginError(w http.ResponseWriter, form loginForm, status int) {
	w.WriteHeader(status)
	s.render(w, "login", form)
}

// startSession logs the user in. err is from the step before.
func (s *HTTPServer) startSession(w http.ResponseWriter, r *http.Request, form loginForm, user store.User, err error) {
	var token string
	if err == nil {
		token, err = s.Store.CreateSession(r.Context(), user.ID)
	}
	s.setSession(w, r, form, token, err)
}

// setSession sets the cookie and sends the player on. err is from the step before.
func (s *HTTPServer) setSession(w http.ResponseWriter, r *http.Request, form loginForm, token string, err error) {
	if err != nil {
		slog.Error("login failed", "error", err)
		form.Error = "Algo falló de nuestro lado. Probá de nuevo."
		s.loginError(w, form, http.StatusServiceUnavailable)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   int(store.SessionLife.Seconds()),
		HttpOnly: true,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		SameSite: http.SameSiteLaxMode,
	})
	// Any other value could send the player to another site.
	next := form.Next
	if !strings.HasPrefix(next, "/rooms/") && next != "/admin" {
		next = "/lobby"
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}
