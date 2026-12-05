package httpapi

import (
	"net/http"
	"net/netip"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/scope"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type assetCreateRequest struct {
	Type         string     `json:"type"`
	Value        string     `json:"value"`
	ParentID     *uuid.UUID `json:"parent_id"`
	DiscoveredBy string     `json:"discovered_by"`
}

type assetUpdateRequest struct {
	Value        *string `json:"value"`
	DiscoveredBy *string `json:"discovered_by"`
}

func normalizeAssetValue(typ, value string) (string, error) {
	v := strings.TrimSpace(value)
	switch typ {
	case "domain", "subdomain":
		return scope.NormalizeHost(v)
	case "ip":
		addr, err := netip.ParseAddr(strings.Trim(v, "[]"))
		if err != nil {
			return "", errBadValue("ip must be a valid IPv4/IPv6 address")
		}
		return addr.String(), nil
	case "service", "endpoint":
		if v == "" || len(v) > 2048 {
			return "", errBadValue("value must be 1-2048 chars")
		}
		return v, nil
	default:
		return "", errBadValue("type must be one of: " + strings.Join(model.AssetTypes, ", "))
	}
}

type errBadValue string

func (e errBadValue) Error() string { return string(e) }

func (s *Server) createAsset(w http.ResponseWriter, r *http.Request) {
	engagementID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetEngagement(r.Context(), engagementID); err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	var req assetCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	value, err := normalizeAssetValue(req.Type, req.Value)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	if len(req.DiscoveredBy) > 120 {
		writeValidation(w, "discovered_by must be <= 120 chars")
		return
	}
	a, err := s.store.CreateAsset(r.Context(), model.Asset{
		EngagementID: engagementID, Type: req.Type, Value: value,
		ParentID: req.ParentID, DiscoveredBy: req.DiscoveredBy,
	})
	if err != nil {
		s.storeErr(w, err, "asset")
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

func (s *Server) listAssets(w http.ResponseWriter, r *http.Request) {
	engagementID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	limit, offset, ok := pagination(w, r)
	if !ok {
		return
	}
	typ, err := queryOneOf(r, "type", model.AssetTypes...)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	coverage, err := queryOneOf(r, "coverage", "tested", "untested")
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	items, total, err := s.store.ListAssets(r.Context(), store.AssetFilter{
		EngagementID: engagementID, Type: typ, Query: r.URL.Query().Get("q"),
		Coverage: coverage, Limit: limit, Offset: offset,
	})
	if err != nil {
		s.storeErr(w, err, "assets")
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (s *Server) getAsset(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	a, err := s.store.GetAsset(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "asset")
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) updateAsset(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req assetUpdateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Value == nil && req.DiscoveredBy == nil {
		writeValidation(w, "provide value and/or discovered_by")
		return
	}
	if req.Value != nil {
		current, err := s.store.GetAsset(r.Context(), id)
		if err != nil {
			s.storeErr(w, err, "asset")
			return
		}
		normalized, err := normalizeAssetValue(current.Type, *req.Value)
		if err != nil {
			writeValidation(w, err.Error())
			return
		}
		req.Value = &normalized
	}
	if req.DiscoveredBy != nil && len(*req.DiscoveredBy) > 120 {
		writeValidation(w, "discovered_by must be <= 120 chars")
		return
	}
	a, err := s.store.UpdateAsset(r.Context(), id, req.Value, req.DiscoveredBy)
	if err != nil {
		s.storeErr(w, err, "asset")
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) deleteAsset(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.store.DeleteAsset(r.Context(), id); err != nil {
		s.storeErr(w, err, "asset")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
