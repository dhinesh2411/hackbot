package httpapi

import (
	"net/http"
)

func (s *Server) coverageGraph(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetEngagement(r.Context(), id); err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	g, err := s.store.CoverageGraph(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "coverage graph")
		return
	}
	writeJSON(w, http.StatusOK, g)
}
