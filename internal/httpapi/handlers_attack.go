package httpapi

import (
	"net/http"

	"github.com/dhinesh2411/hackbot/internal/attack"
)

func (s *Server) listAttackTechniques(w http.ResponseWriter, r *http.Request) {
	items := attack.All()
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "stages": attack.Stages, "total": len(items)})
}
