package httpapi

import (
	"context"
	"net/http"
	"time"
)

// operatorHealth is the single pane for the offensive team: profile quality,
// task budget burn, active sessions and approval depth.
func (s *Server) operatorHealth(w http.ResponseWriter, r *http.Request) {
	engID, err := queryUUID(r, "engagement_id")
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	out, err := s.store.OperatorHealth(r.Context(), engID)
	if err != nil {
		s.storeErr(w, err, "operator health")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.pool.Ping(ctx); err != nil {
		out.DBOK = false
	}
	writeJSON(w, http.StatusOK, out)
}
