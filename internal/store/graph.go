package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

// CreateNode inserts an exploration node.
func (s *Store) CreateNode(ctx context.Context, taskID uuid.UUID, typ string, content json.RawMessage) (*model.ExplorationNode, error) {
	if len(content) == 0 {
		content = json.RawMessage("{}")
	}
	var n model.ExplorationNode
	var raw []byte
	err := s.pool.QueryRow(ctx, `
		INSERT INTO exploration_nodes (task_id, type, content)
		VALUES ($1,$2,$3)
		RETURNING id, task_id, type, content, technique_ids, incident_notes, detected, created_at`, taskID, typ, []byte(content)).
		Scan(&n.ID, &n.TaskID, &n.Type, &raw, &n.TechniqueIDs, &n.IncidentNotes, &n.Detected, &n.CreatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	n.Content = jsonOrEmpty(raw)
	n.TechniqueIDs = jsonOrEmpty(n.TechniqueIDs)
	return &n, nil
}

// GetGraph returns all nodes, edges and anchors for a task.
func (s *Store) GetGraph(ctx context.Context, taskID uuid.UUID) (*model.Graph, error) {
	g := &model.Graph{Nodes: []model.ExplorationNode{}, Edges: []model.ExplorationEdge{}, Anchors: []model.Anchor{}}

	rows, err := s.pool.Query(ctx, `
		SELECT id, task_id, type, content, technique_ids, incident_notes, detected, created_at
		FROM exploration_nodes WHERE task_id = $1 ORDER BY created_at`, taskID)
	if err != nil {
		return nil, mapErr(err)
	}
	for rows.Next() {
		var n model.ExplorationNode
		var raw, techniques []byte
		if err := rows.Scan(&n.ID, &n.TaskID, &n.Type, &raw, &techniques, &n.IncidentNotes, &n.Detected, &n.CreatedAt); err != nil {
			rows.Close()
			return nil, mapErr(err)
		}
		n.Content = jsonOrEmpty(raw)
		n.TechniqueIDs = jsonOrEmpty(techniques)
		g.Nodes = append(g.Nodes, n)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, mapErr(err)
	}
	rows.Close()

	rows, err = s.pool.Query(ctx, `
		SELECT e.from_node_id, e.to_node_id, e.kind, e.created_at
		FROM exploration_edges e
		JOIN exploration_nodes n ON n.id = e.from_node_id
		WHERE n.task_id = $1
		ORDER BY e.created_at`, taskID)
	if err != nil {
		return nil, mapErr(err)
	}
	for rows.Next() {
		var e model.ExplorationEdge
		if err := rows.Scan(&e.FromNodeID, &e.ToNodeID, &e.Kind, &e.CreatedAt); err != nil {
			rows.Close()
			return nil, mapErr(err)
		}
		g.Edges = append(g.Edges, e)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, mapErr(err)
	}
	rows.Close()

	rows, err = s.pool.Query(ctx, `
		SELECT an.node_id, an.asset_id, an.created_at
		FROM anchors an
		JOIN exploration_nodes n ON n.id = an.node_id
		WHERE n.task_id = $1
		ORDER BY an.created_at`, taskID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	for rows.Next() {
		var a model.Anchor
		if err := rows.Scan(&a.NodeID, &a.AssetID, &a.CreatedAt); err != nil {
			return nil, mapErr(err)
		}
		g.Anchors = append(g.Anchors, a)
	}
	return g, mapErr(rows.Err())
}

// CreateEdge links two nodes, enforcing that both belong to the task.
func (s *Store) CreateEdge(ctx context.Context, taskID, from, to uuid.UUID, kind string) error {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO exploration_edges (from_node_id, to_node_id, kind)
		SELECT $2, $3, $4
		WHERE EXISTS (SELECT 1 FROM exploration_nodes WHERE id = $2 AND task_id = $1)
		  AND EXISTS (SELECT 1 FROM exploration_nodes WHERE id = $3 AND task_id = $1)`,
		taskID, from, to, kind)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: edge endpoints must belong to the task", ErrInvalid)
	}
	return nil
}

// CreateAnchor links a node to an asset in the task's engagement.
func (s *Store) CreateAnchor(ctx context.Context, taskID, nodeID, assetID uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO anchors (node_id, asset_id)
		SELECT $2, $3
		WHERE EXISTS (
			SELECT 1 FROM exploration_nodes n WHERE n.id = $2 AND n.task_id = $1
		) AND EXISTS (
			SELECT 1 FROM assets a JOIN tasks t ON t.engagement_id = a.engagement_id
			WHERE a.id = $3 AND t.id = $1
		)`, taskID, nodeID, assetID)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: node or asset does not belong to this task/engagement", ErrInvalid)
	}
	return nil
}

// GetNode loads one exploration node.
func (s *Store) GetNode(ctx context.Context, id uuid.UUID) (*model.ExplorationNode, error) {
	row := s.pool.QueryRow(ctx, `SELECT id, task_id, type, content, technique_ids, incident_notes, detected, created_at
		FROM exploration_nodes WHERE id=$1`, id)
	var n model.ExplorationNode
	var raw, techniques []byte
	if err := row.Scan(&n.ID, &n.TaskID, &n.Type, &raw, &techniques, &n.IncidentNotes, &n.Detected, &n.CreatedAt); err != nil {
		return nil, mapErr(err)
	}
	n.Content = jsonOrEmpty(raw)
	n.TechniqueIDs = jsonOrEmpty(techniques)
	return &n, nil
}

// NodeUpdate is a partial update of DFIR/blue metadata on a node.
type NodeUpdate struct {
	TechniqueIDs  *json.RawMessage
	IncidentNotes *string
	Detected      *string
}

// UpdateNode updates node metadata.
func (s *Store) UpdateNode(ctx context.Context, id uuid.UUID, u NodeUpdate) (*model.ExplorationNode, error) {
	var techniques []byte
	if u.TechniqueIDs != nil {
		techniques = []byte(*u.TechniqueIDs)
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE exploration_nodes SET
			technique_ids = COALESCE($2, technique_ids),
			incident_notes = COALESCE($3, incident_notes),
			detected = COALESCE($4, detected)
		WHERE id=$1
		RETURNING id, task_id, type, content, technique_ids, incident_notes, detected, created_at`,
		id, techniques, u.IncidentNotes, u.Detected)
	var n model.ExplorationNode
	var raw, tech []byte
	if err := row.Scan(&n.ID, &n.TaskID, &n.Type, &raw, &tech, &n.IncidentNotes, &n.Detected, &n.CreatedAt); err != nil {
		return nil, mapErr(err)
	}
	n.Content = jsonOrEmpty(raw)
	n.TechniqueIDs = jsonOrEmpty(tech)
	return &n, nil
}
