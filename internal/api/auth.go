package api

import (
	"errors"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ikirifqi/humifocus/internal/auth"
	"github.com/ikirifqi/humifocus/internal/store"
)

const (
	cookieName = "humifocus_session"
	// loginTTL is how long a login and its cookie live (contract H).
	loginTTL = 90 * 24 * time.Hour
	// extendBelow is the remaining lifetime under which an authenticated
	// request slides the login forward to a full loginTTL again.
	extendBelow = 89 * 24 * time.Hour
)

// userHandler is a handler that runs for a signed-in user.
type userHandler func(w http.ResponseWriter, r *http.Request, u *store.User)

// requireUser resolves the session cookie to its user and calls next, or
// answers 401 unauthorized. A login with under 89 days left is extended to
// 90 days and the cookie is sent again.
func (s *Server) requireUser(next userHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hash, ok := sessionHash(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		ctx := r.Context()
		now := s.now()
		// A login still valid 89 days from now needs no extension; only
		// when that lookup misses is the plain liveness lookup needed.
		u, err := s.deps.Store.LoginUser(ctx, hash, now.Add(extendBelow).UnixMilli())
		if errors.Is(err, store.ErrNotFound) {
			u, err = s.deps.Store.LoginUser(ctx, hash, now.UnixMilli())
			if err == nil {
				err = s.deps.Store.ExtendLogin(ctx, hash, now.Add(loginTTL).UnixMilli())
				if err == nil {
					cookie, _ := r.Cookie(cookieName)
					s.setSessionCookie(w, cookie.Value)
				}
			}
		}
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if err != nil {
			s.internalError(w, r, err)
			return
		}
		next(w, r, u)
	})
}

// sessionHash returns the stored hash of the request's session cookie.
func sessionHash(r *http.Request) ([]byte, bool) {
	cookie, err := r.Cookie(cookieName)
	if err != nil || cookie.Value == "" {
		return nil, false
	}
	hash, err := auth.HashToken(cookie.Value)
	if err != nil {
		return nil, false
	}
	return hash, true
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(loginTTL / time.Second),
		HttpOnly: true,
		Secure:   s.deps.SecureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.deps.SecureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}

// clientIP is the RemoteAddr host, or the last X-Forwarded-For entry when
// proxy headers are trusted (the one appended by the trusted proxy).
func (s *Server) clientIP(r *http.Request) string {
	if s.deps.TrustProxyHeaders {
		if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
			entries := strings.Split(xff[len(xff)-1], ",")
			if last := strings.TrimSpace(entries[len(entries)-1]); last != "" {
				return last
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// loginUser is the user part of the login answer. Todo 13 replaces the whole
// login answer with the State of contract G.
type loginUser struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decode(w, r, &req) {
		return
	}
	emailKey := "email:" + store.NormalizeEmail(req.Email)
	ipKey := "ip:" + s.clientIP(r)
	if s.tooManyAttempts(w, emailKey, ipKey) {
		return
	}

	ctx := r.Context()
	u, err := s.deps.Store.UserByEmail(ctx, req.Email)
	var ok bool
	switch {
	case errors.Is(err, store.ErrNotFound):
		ok = auth.DummyVerify(req.Password)
	case err != nil:
		s.internalError(w, r, err)
		return
	default:
		ok = auth.VerifyPassword(req.Password, u.PasswordHash)
	}
	if !ok {
		s.throttle.Fail(emailKey)
		s.throttle.Fail(ipKey)
		if s.tooManyAttempts(w, emailKey, ipKey) {
			return
		}
		writeError(w, http.StatusUnauthorized, "invalid_credentials")
		return
	}
	s.throttle.Reset(emailKey)

	token, hash := auth.NewToken()
	now := s.now()
	if err := s.deps.Store.CreateLogin(ctx, u.ID, hash, now.UnixMilli(), now.Add(loginTTL).UnixMilli()); err != nil {
		s.internalError(w, r, err)
		return
	}
	s.setSessionCookie(w, token)
	writeJSON(w, http.StatusOK, map[string]loginUser{"user": {ID: u.ID, Email: u.Email}})
}

// tooManyAttempts answers 429 with Retry-After when any key is blocked.
func (s *Server) tooManyAttempts(w http.ResponseWriter, keys ...string) bool {
	var wait time.Duration
	for _, key := range keys {
		if blocked, d := s.throttle.Blocked(key); blocked && d > wait {
			wait = d
		}
	}
	if wait == 0 {
		return false
	}
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
	writeError(w, http.StatusTooManyRequests, "too_many_attempts")
	return true
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if hash, ok := sessionHash(r); ok {
		if err := s.deps.Store.DeleteLogin(r.Context(), hash); err != nil {
			s.internalError(w, r, err)
			return
		}
	}
	s.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// internalError logs err (never request data) and answers 500.
func (s *Server) internalError(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	writeError(w, http.StatusInternalServerError, "internal_error")
}
