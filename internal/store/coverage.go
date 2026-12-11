package store

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

// CoverageGraph returns engagement-wide assets, anchors/nodes and findings for
// the coverage and exploration graphs.
func (s *Store) CoverageGraph(ctx context.Context, engagementID uuid.UUID) (*model.CoverageGraph, error) {
	g := &model.CoverageGraph{
		Assets: []model.AssetWithCoverage{}, Anchors: []model.CoverageAnchor{}, Findings: []model.Finding{},
	}
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.engagement_id, a.type, a.value, a.parent_id, a.discovered_by, a.created_at,
		       COALESCE(c.tested,false), COALESCE(c.findings_count,0), c.last_activity_at
		FROM assets a LEFT JOIN asset_coverage c ON c.asset_id=a.id
		WHERE a.engagement_id=$1 ORDER BY a.type, a.value`, engagementID)
	if err != nil {
		return nil, mapErr(err)
	}
	for rows.Next() {
		var a model.AssetWithCoverage
		if err := rows.Scan(&a.ID, &a.EngagementID, &a.Type, &a.Value, &a.ParentID, &a.DiscoveredBy, &a.CreatedAt,
			&a.Tested, &a.FindingsCount, &a.LastActivityAt); err != nil {
			rows.Close()
			return nil, mapErr(err)
		}
		g.Assets = append(g.Assets, a)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, mapErr(err)
	}
	rows.Close()

	rows, err = s.pool.Query(ctx, `
		SELECT an.asset_id, n.id, n.type, n.content, t.id, t.goal
		FROM anchors an
		JOIN exploration_nodes n ON n.id = an.node_id
		JOIN tasks t ON t.id = n.task_id
		WHERE t.engagement_id = $1
		ORDER BY n.created_at`, engagementID)
	if err != nil {
		return nil, mapErr(err)
	}
	for rows.Next() {
		var a model.CoverageAnchor
		var content []byte
		if err := rows.Scan(&a.AssetID, &a.NodeID, &a.NodeType, &content, &a.TaskID, &a.TaskGoal); err != nil {
			rows.Close()
			return nil, mapErr(err)
		}
		a.Content = json.RawMessage(content)
		if len(a.Content) == 0 {
			a.Content = json.RawMessage("{}")
		}
		g.Anchors = append(g.Anchors, a)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, mapErr(err)
	}
	rows.Close()

	rows, err = s.pool.Query(ctx, `
		SELECT f.id, f.task_id, f.node_id, f.title, f.severity, f.poc, f.evidence_id, f.status,
		       f.technique_ids, f.incident_notes, f.detected, f.assigned_to,
		       f.cvss_vector, f.cvss_score, f.vrt, f.cwe, f.remediation,
		       f.endpoint, f.method, f.path, f.param, f.vulnerability_class, f.created_at, f.updated_at
		FROM findings f JOIN tasks t ON t.id=f.task_id
		WHERE t.engagement_id=$1 ORDER BY f.created_at DESC`, engagementID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	for rows.Next() {
		var f model.Finding
		var poc, techniques []byte
		if err := rows.Scan(&f.ID, &f.TaskID, &f.NodeID, &f.Title, &f.Severity, &poc, &f.EvidenceID,
			&f.Status, &techniques, &f.IncidentNotes, &f.Detected, &f.AssignedTo,
			&f.CVSSVector, &f.CVSSScore, &f.VRT, &f.CWE, &f.Remediation,
			&f.Endpoint, &f.Method, &f.Path, &f.Param, &f.VulnerabilityClass, &f.CreatedAt, &f.UpdatedAt); err != nil {
			return nil, mapErr(err)
		}
		f.PoC = jsonOrEmpty(poc)
		f.TechniqueIDs = jsonOrEmpty(techniques)
		g.Findings = append(g.Findings, f)
	}
	return g, mapErr(rows.Err())
}
