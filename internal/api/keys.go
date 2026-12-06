package api

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/ikirifqi/humifocus/internal/auth"
	"github.com/ikirifqi/humifocus/internal/store"
)

// maxAccessKeys caps how many keys one user may hold.
const maxAccessKeys = 50

// accessKey is a key as the app lists it; the secret is never in it.
type accessKey struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedAt  int64  `json:"createdAt"`
	LastUsedAt *int64 `json:"lastUsedAt"`
}

func toAccessKey(k *store.AccessKey) accessKey {
	return accessKey{ID: k.ID, Name: k.Name, CreatedAt: k.CreatedAt, LastUsedAt: k.LastUsedAt}
}

// handleListKeys answers {"keys":[...]}, the signed-in user's access keys.
func (s *Server) handleListKeys(w http.ResponseWriter, r *http.Request, u *store.User) {
	keys, err := s.deps.Store.ListAccessKeys(r.Context(), u.ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	out := make([]accessKey, len(keys))
	for i, k := range keys {
		out[i] = toAccessKey(k)
	}
	writeJSON(w, http.StatusOK, map[string][]accessKey{"keys": out})
}

type createKeyRequest struct {
	Name string `json:"name"`
}

// handleCreateKey makes a key named 1 to 100 characters after trimming and
// answers 201 with it and its secret, the only time the secret is sent.
func (s *Server) handleCreateKey(w http.ResponseWriter, r *http.Request, u *store.User) {
	var req createKeyRequest
	if !decode(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 100 {
		writeError(w, http.StatusUnprocessableEntity, "invalid_request")
		return
	}
	ctx := r.Context()
	keys, err := s.deps.Store.ListAccessKeys(ctx, u.ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if len(keys) >= maxAccessKeys {
		writeError(w, http.StatusUnprocessableEntity, "too_many_keys")
		return
	}
	secret, hash := auth.NewAccessKey()
	k, err := s.deps.Store.CreateAccessKey(ctx, u.ID, name, hash, s.now().UnixMilli())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		Key    accessKey `json:"key"`
		Secret string    `json:"secret"`
	}{toAccessKey(k), secret})
}

// handleDeleteKey revokes one of the signed-in user's keys; it stops working
// at once. Another user's key is 404.
func (s *Server) handleDeleteKey(w http.ResponseWriter, r *http.Request, u *store.User) {
	err := s.deps.Store.DeleteAccessKey(r.Context(), u.ID, r.PathValue("id"))
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	case err != nil:
		s.internalError(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
