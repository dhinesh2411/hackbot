package httpapi

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type userCreateRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

type userUpdateRequest struct {
	Role     *string `json:"role"`
	Enabled  *bool   `json:"enabled"`
	Password string  `json:"password"`
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListUsers(r.Context())
	if err != nil {
		s.storeErr(w, err, "users")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var req userCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	req.Role = strings.ToLower(strings.TrimSpace(req.Role))
	if req.Username == "" || len(req.Username) > 120 {
		writeValidation(w, "username is required (1-120 chars)")
		return
	}
	if !model.Contains(model.UserRoles, req.Role) {
		writeValidation(w, "role must be one of: "+strings.Join(model.UserRoles, ", "))
		return
	}
	hash, err := store.HashPassword(req.Password)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	u, err := s.store.CreateUser(r.Context(), req.Username, req.Role, hash)
	if err != nil {
		s.storeErr(w, err, "user")
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req userUpdateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Role == nil && req.Enabled == nil && req.Password == "" {
		writeValidation(w, "provide at least one editable user field")
		return
	}
	if req.Role != nil {
		role := strings.ToLower(strings.TrimSpace(*req.Role))
		if !model.Contains(model.UserRoles, role) {
			writeValidation(w, "role must be one of: "+strings.Join(model.UserRoles, ", "))
			return
		}
		req.Role = &role
	}
	if req.Role != nil || req.Enabled != nil {
		admins, err := s.store.CountEnabledAdmins(r.Context())
		if err != nil {
			s.storeErr(w, err, "users")
			return
		}
		target, err := s.store.GetUser(r.Context(), id)
		if err != nil {
			s.storeErr(w, err, "user")
			return
		}
		// If this update removes the last admin, refuse.
		if target.Role == "admin" && admins <= 1 && ((req.Role != nil && *req.Role != "admin") || (req.Enabled != nil && !*req.Enabled)) {
			writeValidation(w, "cannot remove or disable the last admin")
			return
		}
	}
	u, err := s.store.UpdateUser(r.Context(), id, store.UserUpdate{
		Role: req.Role, Enabled: req.Enabled, Password: req.Password,
	})
	if err != nil {
		s.storeErr(w, err, "user")
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	admins, err := s.store.CountEnabledAdmins(r.Context())
	if err != nil {
		s.storeErr(w, err, "users")
		return
	}
	// The target may not be an admin; a conservative check on the last admin is
	// still the correct guard when the count is one.
	if admins <= 1 {
		users, err := s.store.ListUsers(r.Context())
		if err == nil {
			for _, u := range users {
				if u.ID == id && u.Role == "admin" {
					writeValidation(w, "cannot delete the last admin")
					return
				}
			}
		}
	}
	if err := s.store.DeleteUser(r.Context(), id); err != nil {
		s.storeErr(w, err, "user")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

var _ = uuid.Nil
