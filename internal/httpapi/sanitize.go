package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/dhinesh2411/hackbot/internal/model"
)

// wantsSanitized is true for the blue role or an explicit operator toggle.
func wantsSanitized(r *http.Request, role string) bool {
	return role == "blue" || r.URL.Query().Get("sanitized") == "1"
}

func sanitizeFinding(f *model.Finding) {
	f.PoC = json.RawMessage("{}")
}

func sanitizeFindingDetail(d *model.FindingDetail) {
	sanitizeFinding(&d.Finding)
	if d.Evidence != nil {
		sanitizeEvidence(d.Evidence)
	}
}

func sanitizeEvidence(e *model.Evidence) {
	e.Request = json.RawMessage("{}")
	e.Response = json.RawMessage("{}")
}
