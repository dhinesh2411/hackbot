package store

import (
	"context"
	"encoding/json"
	"github.com/dhinesh2411/hackbot/internal/model"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Endpoint struct {
	ID           uuid.UUID       `json:"id"`
	EngagementID uuid.UUID       `json:"engagement_id"`
	Host         string          `json:"host"`
	AssetID      *uuid.UUID      `json:"asset_id"`
	Method       string          `json:"method"`
	Path         string          `json:"path"`
	Params       json.RawMessage `json:"params"`
	AuthRequired bool            `json:"auth_required"`
	DetectedTech string          `json:"detected_tech"`
	Source       string          `json:"source"`
	FirstSeen    time.Time       `json:"first_seen"`
	LastSeen     time.Time       `json:"last_seen"`
}
type EndpointTest struct {
	ID                 uuid.UUID  `json:"id"`
	EndpointID         uuid.UUID  `json:"endpoint_id"`
	VulnerabilityClass string     `json:"vulnerability_class"`
	PrincipalID        *uuid.UUID `json:"principal_id"`
	Result             string     `json:"result"`
	EvidenceID         *uuid.UUID `json:"evidence_id"`
	TestedAt           time.Time  `json:"tested_at"`
}
type EndpointImport struct {
	Host, Method, Path, Source, DetectedTech string
	AssetID                                  *uuid.UUID
	Params                                   json.RawMessage
	AuthRequired                             bool
}

func (s *Store) UpsertEndpoint(ctx context.Context, engagementID uuid.UUID, in EndpointImport) (*Endpoint, error) {
	if in.Method == "" {
		in.Method = "GET"
	}
	if len(in.Params) == 0 {
		in.Params = json.RawMessage("[]")
	}
	row := s.pool.QueryRow(ctx, `INSERT INTO endpoints (engagement_id,host,asset_id,method,path,params,auth_required,detected_tech,source) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (engagement_id,host,method,path) DO UPDATE SET last_seen=now(), params=EXCLUDED.params, asset_id=COALESCE(EXCLUDED.asset_id,endpoints.asset_id), detected_tech=CASE WHEN EXCLUDED.detected_tech<>'' THEN EXCLUDED.detected_tech ELSE endpoints.detected_tech END RETURNING id,engagement_id,host,asset_id,method,path,params,auth_required,detected_tech,source,first_seen,last_seen`, engagementID, in.Host, in.AssetID, strings.ToUpper(in.Method), in.Path, []byte(in.Params), in.AuthRequired, in.DetectedTech, in.Source)
	var e Endpoint
	var p []byte
	if err := row.Scan(&e.ID, &e.EngagementID, &e.Host, &e.AssetID, &e.Method, &e.Path, &p, &e.AuthRequired, &e.DetectedTech, &e.Source, &e.FirstSeen, &e.LastSeen); err != nil {
		return nil, mapErr(err)
	}
	e.Params = jsonArrayOrEmpty(p)
	return &e, nil
}
func (s *Store) ListEndpoints(ctx context.Context, engagementID uuid.UUID) ([]Endpoint, error) {
	rows, e := s.pool.Query(ctx, `SELECT id,engagement_id,host,asset_id,method,path,params,auth_required,detected_tech,source,first_seen,last_seen FROM endpoints WHERE engagement_id=$1 ORDER BY host,path,method`, engagementID)
	if e != nil {
		return nil, mapErr(e)
	}
	defer rows.Close()
	out := []Endpoint{}
	for rows.Next() {
		var x Endpoint
		var p []byte
		if e := rows.Scan(&x.ID, &x.EngagementID, &x.Host, &x.AssetID, &x.Method, &x.Path, &p, &x.AuthRequired, &x.DetectedTech, &x.Source, &x.FirstSeen, &x.LastSeen); e != nil {
			return nil, e
		}
		x.Params = jsonArrayOrEmpty(p)
		out = append(out, x)
	}
	return out, mapErr(rows.Err())
}
func (s *Store) UpsertEndpointTest(ctx context.Context, endpointID uuid.UUID, class string, principalID *uuid.UUID, result string, evidenceID *uuid.UUID) (*EndpointTest, error) {
	if result == "" {
		result = "untested"
	}
	row := s.pool.QueryRow(ctx, `INSERT INTO endpoint_tests (endpoint_id,vulnerability_class,principal_id,result,evidence_id) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (endpoint_id,vulnerability_class,principal_key) DO UPDATE SET result=EXCLUDED.result,evidence_id=EXCLUDED.evidence_id,tested_at=now() RETURNING id,endpoint_id,vulnerability_class,principal_id,result,evidence_id,tested_at`, endpointID, class, principalID, result, evidenceID)
	var t EndpointTest
	if e := row.Scan(&t.ID, &t.EndpointID, &t.VulnerabilityClass, &t.PrincipalID, &t.Result, &t.EvidenceID, &t.TestedAt); e != nil {
		return nil, mapErr(e)
	}
	return &t, nil
}
func (s *Store) ListEndpointTests(ctx context.Context, engagementID uuid.UUID) ([]EndpointTest, error) {
	rows, e := s.pool.Query(ctx, `SELECT t.id,t.endpoint_id,t.vulnerability_class,t.principal_id,t.result,t.evidence_id,t.tested_at FROM endpoint_tests t JOIN endpoints e ON e.id=t.endpoint_id WHERE e.engagement_id=$1`, engagementID)
	if e != nil {
		return nil, mapErr(e)
	}
	defer rows.Close()
	out := []EndpointTest{}
	for rows.Next() {
		var t EndpointTest
		if e := rows.Scan(&t.ID, &t.EndpointID, &t.VulnerabilityClass, &t.PrincipalID, &t.Result, &t.EvidenceID, &t.TestedAt); e != nil {
			return nil, e
		}
		out = append(out, t)
	}
	return out, mapErr(rows.Err())
}

func (s *Store) GetEndpoint(ctx context.Context, id uuid.UUID) (*Endpoint, error) {
	row := s.pool.QueryRow(ctx, `SELECT id,engagement_id,host,asset_id,method,path,params,auth_required,detected_tech,source,first_seen,last_seen FROM endpoints WHERE id=$1`, id)
	var e Endpoint
	var p []byte
	if err := row.Scan(&e.ID, &e.EngagementID, &e.Host, &e.AssetID, &e.Method, &e.Path, &p, &e.AuthRequired, &e.DetectedTech, &e.Source, &e.FirstSeen, &e.LastSeen); err != nil {
		return nil, mapErr(err)
	}
	e.Params = jsonArrayOrEmpty(p)
	return &e, nil
}
func (s *Store) FindingsByFingerprint(ctx context.Context, fingerprint string) (*model.Finding, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+findingColumns+` FROM findings WHERE fingerprint=$1`, fingerprint)
	f, err := scanFinding(row)
	if err != nil {
		return nil, err
	}
	return &f, nil
}
func (s *Store) SetFindingFingerprint(ctx context.Context, id uuid.UUID, fingerprint string) error {
	_, err := s.pool.Exec(ctx, `UPDATE findings SET fingerprint=$2 WHERE id=$1`, id, fingerprint)
	return mapErr(err)
}
func (s *Store) AddFindingContribution(ctx context.Context, findingID uuid.UUID, toolCallID, sessionID *uuid.UUID, source string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO finding_contributions (finding_id,tool_call_id,session_id,source) VALUES ($1,$2,$3,$4)`, findingID, toolCallID, sessionID, source)
	return mapErr(err)
}
func (s *Store) SetFindingVerification(ctx context.Context, id uuid.UUID, status, reason string, attempts []byte) error {
	_, err := s.pool.Exec(ctx, `UPDATE findings SET verification_status=$2,verification_reason=$3,verification_attempts=$4 WHERE id=$1`, id, status, reason, attempts)
	return mapErr(err)
}

func (s *Store) ListFindingContributions(ctx context.Context, findingID uuid.UUID) ([]map[string]any, error) {
	rows, err := s.pool.Query(ctx, `SELECT id,tool_call_id,session_id,source,created_at FROM finding_contributions WHERE finding_id=$1 ORDER BY created_at`, findingID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var tc, ss *uuid.UUID
		var src string
		var at time.Time
		if err := rows.Scan(&id, &tc, &ss, &src, &at); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "tool_call_id": tc, "session_id": ss, "source": src, "created_at": at})
	}
	return out, mapErr(rows.Err())
}

func (s *Store) SetEndpointAuthRequired(ctx context.Context, endpointID uuid.UUID, required bool) error {
	_, err := s.pool.Exec(ctx, `UPDATE endpoints SET auth_required=$2 WHERE id=$1`, endpointID, required)
	return mapErr(err)
}

// TriageTest is one non-applicable endpoint/class/principal cell to mark
// inconclusive. It never overwrites an existing test.
type TriageTest struct {
	EndpointID  uuid.UUID
	Class       string
	PrincipalID *uuid.UUID
}

// BulkTriageEndpointTests inserts inconclusive coverage rows in one
// transaction. Existing tests (clean/vulnerable/inconclusive) are preserved.
func (s *Store) BulkTriageEndpointTests(ctx context.Context, rows []TriageTest) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, mapErr(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	inserted := 0
	for _, r := range rows {
		tag, err := tx.Exec(ctx, `INSERT INTO endpoint_tests
			(endpoint_id,vulnerability_class,principal_id,result)
			VALUES ($1,$2,$3,'inconclusive')
			ON CONFLICT (endpoint_id,vulnerability_class,principal_key) DO NOTHING`,
			r.EndpointID, r.Class, r.PrincipalID)
		if err != nil {
			return inserted, mapErr(err)
		}
		inserted += int(tag.RowsAffected())
	}
	if err := tx.Commit(ctx); err != nil {
		return inserted, mapErr(err)
	}
	return inserted, nil
}
