package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

const findingColumns = `id, task_id, node_id, title, severity, poc, evidence_id, principal_id,
	fingerprint, verification_status, verification_reason, status,
	technique_ids, incident_notes, detected, assigned_to,
	cvss_vector, cvss_score, vrt, cwe, remediation,
	endpoint, method, path, param, vulnerability_class, created_at, updated_at`

func scanFinding(row Scanner) (model.Finding, error) {
	var f model.Finding
	var poc, techniques []byte
	var fingerprint, verificationStatus, verificationReason *string
	if err := row.Scan(&f.ID, &f.TaskID, &f.NodeID, &f.Title, &f.Severity, &poc,
		&f.EvidenceID, &f.PrincipalID, &fingerprint, &verificationStatus, &verificationReason,
		&f.Status, &techniques, &f.IncidentNotes, &f.Detected, &f.AssignedTo,
		&f.CVSSVector, &f.CVSSScore, &f.VRT, &f.CWE, &f.Remediation,
		&f.Endpoint, &f.Method, &f.Path, &f.Param, &f.VulnerabilityClass,
		&f.CreatedAt, &f.UpdatedAt); err != nil {
		return f, mapErr(err)
	}
	if fingerprint != nil {
		f.Fingerprint = *fingerprint
	}
	if verificationStatus != nil {
		f.VerificationStatus = *verificationStatus
	}
	if verificationReason != nil {
		f.VerificationReason = *verificationReason
	}
	f.PoC = jsonOrEmpty(poc)
	f.TechniqueIDs = jsonOrEmpty(techniques)
	return f, nil
}

// CreateFindingParams describes a finding.
type CreateFindingParams struct {
	TaskID             uuid.UUID
	NodeID             *uuid.UUID
	Title              string
	Severity           string
	PoC                json.RawMessage
	EvidenceID         *uuid.UUID
	PrincipalID        *uuid.UUID
	Status             string
	TechniqueIDs       json.RawMessage
	IncidentNotes      string
	Detected           string
	AssignedTo         string
	CVSSVector         string
	CVSSScore          *float64
	VRT                string
	CWE                string
	Remediation        string
	Endpoint           string
	Method             string
	Path               string
	Param              string
	VulnerabilityClass string
}

// CreateFinding inserts a finding, validating the node belongs to the task.
func (s *Store) CreateFinding(ctx context.Context, p CreateFindingParams) (*model.Finding, error) {
	if len(p.PoC) == 0 {
		p.PoC = json.RawMessage("{}")
	}
	if p.Status == "" {
		p.Status = "unverified"
	}
	if len(p.TechniqueIDs) == 0 {
		p.TechniqueIDs = json.RawMessage("[]")
	}
	if p.Detected == "" {
		p.Detected = "unknown"
	}
	row := s.pool.QueryRow(ctx, `
		INSERT INTO findings (task_id, node_id, title, severity, poc, evidence_id, principal_id, status,
			technique_ids, incident_notes, detected, assigned_to,
			cvss_vector, cvss_score, vrt, cwe, remediation,
			endpoint, method, path, param, vulnerability_class)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22
		WHERE ($2::uuid IS NULL OR EXISTS (
			SELECT 1 FROM exploration_nodes WHERE id = $2 AND task_id = $1
		))
		RETURNING `+findingColumns,
		p.TaskID, p.NodeID, p.Title, p.Severity, []byte(p.PoC), p.EvidenceID, p.PrincipalID, p.Status,
		[]byte(p.TechniqueIDs), p.IncidentNotes, p.Detected, p.AssignedTo,
		p.CVSSVector, p.CVSSScore, p.VRT, p.CWE, p.Remediation,
		p.Endpoint, p.Method, p.Path, p.Param, p.VulnerabilityClass)
	f, err := scanFinding(row)
	if err != nil {
		if err == ErrNotFound {
			return nil, fmt.Errorf("%w: node does not belong to task", ErrInvalid)
		}
		return nil, err
	}
	return &f, nil
}

// GetFinding loads one finding.
func (s *Store) GetFinding(ctx context.Context, id uuid.UUID) (*model.Finding, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+findingColumns+` FROM findings WHERE id = $1`, id)
	f, err := scanFinding(row)
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// GetFindingDetail loads a finding and inlines its evidence when present.
func (s *Store) GetFindingDetail(ctx context.Context, id uuid.UUID) (*model.FindingDetail, error) {
	f, err := s.GetFinding(ctx, id)
	if err != nil {
		return nil, err
	}
	d := &model.FindingDetail{Finding: *f}
	if f.EvidenceID != nil {
		if ev, err := s.GetEvidence(ctx, *f.EvidenceID); err == nil {
			d.Evidence = ev
		}
	}
	return d, nil
}

// FindingFilter selects a page of findings.
type FindingFilter struct {
	EngagementID *uuid.UUID
	TaskID       *uuid.UUID
	Status       string
	Severity     string
	AssignedTo   string
	Query        string
	Limit        int
	Offset       int
}

func (f FindingFilter) where() (string, []any) {
	where := []string{"true"}
	args := []any{}
	if f.EngagementID != nil {
		args = append(args, *f.EngagementID)
		where = append(where, fmt.Sprintf("t.engagement_id = $%d", len(args)))
	}
	if f.TaskID != nil {
		args = append(args, *f.TaskID)
		where = append(where, fmt.Sprintf("f.task_id = $%d", len(args)))
	}
	if f.Status != "" {
		args = append(args, f.Status)
		where = append(where, fmt.Sprintf("f.status = $%d", len(args)))
	}
	if f.Severity != "" {
		args = append(args, f.Severity)
		where = append(where, fmt.Sprintf("f.severity = $%d", len(args)))
	}
	if f.AssignedTo != "" {
		args = append(args, f.AssignedTo)
		where = append(where, fmt.Sprintf("f.assigned_to = $%d", len(args)))
	}
	if f.Query != "" {
		args = append(args, "%"+f.Query+"%")
		where = append(where, fmt.Sprintf("f.title ILIKE $%d", len(args)))
	}
	return joinWhere(where), args
}

// ListFindings returns findings newest-first.
func (s *Store) ListFindings(ctx context.Context, f FindingFilter) ([]model.Finding, int64, error) {
	limit, offset := clampPagination(f.Limit, f.Offset)
	whereSQL, args := f.where()

	var total int64
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM findings f JOIN tasks t ON t.id = f.task_id WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, mapErr(err)
	}
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT f.id, f.task_id, f.node_id, f.title, f.severity, f.poc, f.evidence_id, f.principal_id,
		       f.fingerprint, f.verification_status, f.verification_reason, f.status,
		       f.technique_ids, f.incident_notes, f.detected, f.assigned_to,
		       f.cvss_vector, f.cvss_score, f.vrt, f.cwe, f.remediation,
		       f.endpoint, f.method, f.path, f.param, f.vulnerability_class, f.created_at, f.updated_at
		FROM findings f JOIN tasks t ON t.id = f.task_id
		WHERE %s
		ORDER BY f.created_at DESC
		LIMIT $%d OFFSET $%d`, whereSQL, len(args)+1, len(args)+2), listArgs...)
	if err != nil {
		return nil, 0, mapErr(err)
	}
	defer rows.Close()
	out := []model.Finding{}
	for rows.Next() {
		f, err := scanFinding(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, f)
	}
	return out, total, mapErr(rows.Err())
}

// FindingUpdate is a partial update.
type FindingUpdate struct {
	Title              *string
	Severity           *string
	PoC                *json.RawMessage
	EvidenceID         *uuid.UUID
	Status             *string
	TechniqueIDs       *json.RawMessage
	IncidentNotes      *string
	Detected           *string
	AssignedTo         *string
	CVSSVector         *string
	CVSSScore          *float64
	VRT                *string
	CWE                *string
	Remediation        *string
	Endpoint           *string
	Method             *string
	Path               *string
	Param              *string
	VulnerabilityClass *string
}

// UpdateFinding applies a partial update.
func (s *Store) UpdateFinding(ctx context.Context, id uuid.UUID, u FindingUpdate) (*model.Finding, error) {
	var poc, techniques []byte
	if u.PoC != nil {
		poc = []byte(*u.PoC)
	}
	if u.TechniqueIDs != nil {
		techniques = []byte(*u.TechniqueIDs)
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE findings SET
			title = COALESCE($2, title),
			severity = COALESCE($3, severity),
			poc = COALESCE($4, poc),
			evidence_id = COALESCE($5, evidence_id),
			status = COALESCE($6, status),
			technique_ids = COALESCE($7, technique_ids),
			incident_notes = COALESCE($8, incident_notes),
			detected = COALESCE($9, detected),
			assigned_to = COALESCE($10, assigned_to),
			cvss_vector = COALESCE($11, cvss_vector),
			cvss_score = COALESCE($12, cvss_score),
			vrt = COALESCE($13, vrt),
			cwe = COALESCE($14, cwe),
			remediation = COALESCE($15, remediation),
			endpoint = COALESCE($16, endpoint),
			method = COALESCE($17, method),
			path = COALESCE($18, path),
			param = COALESCE($19, param),
			vulnerability_class = COALESCE($20, vulnerability_class)
		WHERE id = $1
		RETURNING `+findingColumns,
		id, u.Title, u.Severity, poc, u.EvidenceID, u.Status, techniques, u.IncidentNotes, u.Detected, u.AssignedTo,
		u.CVSSVector, u.CVSSScore, u.VRT, u.CWE, u.Remediation,
		u.Endpoint, u.Method, u.Path, u.Param, u.VulnerabilityClass)
	f, err := scanFinding(row)
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// BulkUpdateFindingStatus updates up to N findings and returns the new rows.
func (s *Store) BulkUpdateFindingStatus(ctx context.Context, ids []string, status string) ([]model.Finding, error) {
	rows, err := s.pool.Query(ctx, `
		UPDATE findings SET status = $2
		WHERE id = ANY($1::uuid[])
		RETURNING `+findingColumns, ids, status)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.Finding{}
	for rows.Next() {
		f, err := scanFinding(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, mapErr(rows.Err())
}

// DeleteFinding removes a finding.
func (s *Store) DeleteFinding(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM findings WHERE id = $1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListFindingsWithEvidence returns a task's findings (severity ordered) with
// evidence inlined, for the report exporter.
func (s *Store) ListFindingsWithEvidence(ctx context.Context, taskID uuid.UUID) ([]model.FindingDetail, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT f.id, f.task_id, f.node_id, f.title, f.severity, f.poc, f.evidence_id, f.principal_id,
		       f.fingerprint, f.verification_status, f.verification_reason, f.status,
		       f.technique_ids, f.incident_notes, f.detected, f.assigned_to,
		       f.cvss_vector, f.cvss_score, f.vrt, f.cwe, f.remediation,
		       f.endpoint, f.method, f.path, f.param, f.vulnerability_class, f.created_at, f.updated_at,
		       e.id, e.task_id, e.principal_id, e.request, e.response, e.method, e.url, e.status_code, e.sha256, e.size_bytes, e.source, e.captured_at, e.annotations
		FROM findings f
		LEFT JOIN evidence e ON e.id = f.evidence_id
		WHERE f.task_id = $1
		ORDER BY CASE f.severity
			WHEN 'critical' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2
			WHEN 'low' THEN 3 ELSE 4 END, f.created_at`, taskID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.FindingDetail{}
	for rows.Next() {
		var d model.FindingDetail
		var poc, techniques, req, resp, evAnns []byte
		var evID, evTask, evPrincipal *uuid.UUID
		var fingerprint, verificationStatus, verificationReason *string
		var evMethod, evURL, evSHA, evSource *string
		var evStatus *int
		var evSize *int64
		var evCaptured *time.Time
		if err := rows.Scan(&d.ID, &d.TaskID, &d.NodeID, &d.Title, &d.Severity, &poc, &d.EvidenceID, &d.PrincipalID,
			&fingerprint, &verificationStatus, &verificationReason, &d.Status,
			&techniques, &d.IncidentNotes, &d.Detected, &d.AssignedTo,
			&d.CVSSVector, &d.CVSSScore, &d.VRT, &d.CWE, &d.Remediation,
			&d.Endpoint, &d.Method, &d.Path, &d.Param, &d.VulnerabilityClass, &d.CreatedAt, &d.UpdatedAt,
			&evID, &evTask, &evPrincipal, &req, &resp, &evMethod, &evURL, &evStatus, &evSHA, &evSize, &evSource, &evCaptured, &evAnns); err != nil {
			return nil, mapErr(err)
		}
		if fingerprint != nil {
			d.Fingerprint = *fingerprint
		}
		if verificationStatus != nil {
			d.VerificationStatus = *verificationStatus
		}
		if verificationReason != nil {
			d.VerificationReason = *verificationReason
		}
		d.PoC = jsonOrEmpty(poc)
		d.TechniqueIDs = jsonOrEmpty(techniques)
		if evID != nil {
			d.Evidence = &model.Evidence{
				ID: *evID, TaskID: evTask, PrincipalID: evPrincipal, Request: jsonOrEmpty(req), Response: jsonOrEmpty(resp),
				Method: derefString(evMethod), URL: derefString(evURL), StatusCode: evStatus,
				SHA256: derefString(evSHA), SizeBytes: derefInt64(evSize), Source: derefString(evSource),
				Annotations: jsonArrayOrEmpty(evAnns),
			}
			if evCaptured != nil {
				d.Evidence.CapturedAt = *evCaptured
			}
		}
		out = append(out, d)
	}
	return out, mapErr(rows.Err())
}

// MergeFindingDuplicate keeps the original finding but upgrades severity and
// evidence when the duplicate carries a stronger result. Evidence is replaced
// only when the existing reference is NULL, or when the incoming evidence has a
// non-empty response/hash and the existing evidence does not. This prevents an
// empty worker capture from destroying real evidence.
func (s *Store) MergeFindingDuplicate(ctx context.Context, id uuid.UUID, evidenceID *uuid.UUID, severity string) (*model.Finding, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE findings SET
			severity = CASE
				WHEN (CASE $2 WHEN 'critical' THEN 4 WHEN 'high' THEN 3 WHEN 'medium' THEN 2 WHEN 'low' THEN 1 ELSE 0 END) >
				     (CASE severity WHEN 'critical' THEN 4 WHEN 'high' THEN 3 WHEN 'medium' THEN 2 WHEN 'low' THEN 1 ELSE 0 END)
				THEN $2 ELSE severity END,
			evidence_id = CASE
				WHEN evidence_id IS NULL AND $3::uuid IS NOT NULL THEN $3
				WHEN $3::uuid IS NOT NULL
				 AND EXISTS (SELECT 1 FROM evidence ne WHERE ne.id=$3::uuid AND (length(ne.response::text)>2 OR length(ne.sha256)>0))
				 AND NOT EXISTS (SELECT 1 FROM evidence oe WHERE oe.id=findings.evidence_id AND (length(oe.response::text)>2 OR length(oe.sha256)>0))
				THEN $3::uuid ELSE evidence_id END,
			updated_at = now()
		WHERE id=$1 RETURNING `+findingColumns, id, severity, evidenceID)
	f, err := scanFinding(row)
	if err != nil {
		return nil, err
	}
	return &f, nil
}
