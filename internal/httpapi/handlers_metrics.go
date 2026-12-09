package httpapi

import (
	"fmt"
	"net/http"
	"sort"
)

// metrics exposes aggregate counters in Prometheus text format. It never
// includes finding titles, URLs, tokens or other sensitive values.
func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := make([]string, 0, 64)
	add := func(name, help, typ string, rows map[string]int64) {
		out = append(out, fmt.Sprintf("# HELP %s %s", name, help))
		out = append(out, fmt.Sprintf("# TYPE %s %s", name, typ))
		keys := make([]string, 0, len(rows))
		for k := range rows {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if k == "" {
				out = append(out, fmt.Sprintf("%s %d", name, rows[k]))
			} else {
				out = append(out, fmt.Sprintf(`%s{label=%q} %d`, name, k, rows[k]))
			}
		}
	}
	countBy := func(query string) (map[string]int64, error) {
		rows, err := s.pool.Query(ctx, query)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		m := map[string]int64{}
		for rows.Next() {
			var key string
			var n int64
			if err := rows.Scan(&key, &n); err != nil {
				return nil, err
			}
			m[key] = n
		}
		return m, rows.Err()
	}
	tasks, err := countBy(`SELECT status, count(*) FROM tasks GROUP BY status`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "metrics_failed", err.Error(), nil)
		return
	}
	findings, err := countBy(`SELECT severity, count(*) FROM findings GROUP BY severity`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "metrics_failed", err.Error(), nil)
		return
	}
	verification, err := countBy(`SELECT COALESCE(NULLIF(verification_status,''),'unverified'), count(*) FROM findings GROUP BY 1`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "metrics_failed", err.Error(), nil)
		return
	}
	tools, err := countBy(`SELECT status, count(*) FROM tool_calls GROUP BY status`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "metrics_failed", err.Error(), nil)
		return
	}
	active, err := countBy(`SELECT 'active', count(*) FROM sessions WHERE status IN ('starting','running')`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "metrics_failed", err.Error(), nil)
		return
	}
	evidence, err := countBy(`SELECT 'total', count(*) FROM evidence`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "metrics_failed", err.Error(), nil)
		return
	}
	oob, err := countBy(`SELECT 'total', count(*) FROM oob_hits`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "metrics_failed", err.Error(), nil)
		return
	}
	skills, err := countBy(`SELECT CASE WHEN enabled THEN 'enabled' ELSE 'disabled' END, count(*) FROM skills GROUP BY 1`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "metrics_failed", err.Error(), nil)
		return
	}
	add("hackbot_tasks", "Tasks by status.", "gauge", tasks)
	add("hackbot_findings", "Findings by severity.", "gauge", findings)
	add("hackbot_finding_verification", "Findings by verification status.", "gauge", verification)
	add("hackbot_tool_calls", "Tool calls by status.", "gauge", tools)
	add("hackbot_sessions_active", "Sessions currently starting or running.", "gauge", active)
	add("hackbot_evidence_total", "Evidence rows.", "gauge", evidence)
	add("hackbot_oob_hits_total", "Out-of-band callback hits.", "gauge", oob)
	add("hackbot_skills", "Skill catalog by enabled state.", "gauge", skills)
	out = append(out, "# HELP hackbot_build_info Build metadata.")
	out = append(out, "# TYPE hackbot_build_info gauge")
	out = append(out, fmt.Sprintf(`hackbot_build_info{version=%q} 1`, Version))
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	for _, line := range out {
		_, _ = fmt.Fprintln(w, line)
	}
}
