package httpapi

import "net/http"

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := pagination(w, r)
	if !ok {
		return
	}
	items, total, err := s.store.ListAudit(r.Context(), limit, offset)
	if err != nil {
		s.storeErr(w, err, "audit")
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: total, Limit: limit, Offset: offset})
}
