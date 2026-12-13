package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

const toolDefinitionColumns = `id, name, slug, opencode_name, category, tier, binary_or_mcp,
	invocation, requires_network, default_enabled, risk_tier, note, created_at, updated_at`

func scanToolDefinition(row Scanner) (model.ToolDefinition, error) {
	var d model.ToolDefinition
	var inv []byte
	if err := row.Scan(&d.ID, &d.Name, &d.Slug, &d.OpenCodeName, &d.Category, &d.Tier,
		&d.BinaryOrMCP, &inv, &d.RequiresNetwork, &d.DefaultEnabled, &d.RiskTier, &d.Note,
		&d.CreatedAt, &d.UpdatedAt); err != nil {
		return d, mapErr(err)
	}
	d.Invocation = jsonOrEmpty(inv)
	return d, nil
}

// ListToolDefinitions returns the whole registry, ordered for the UI.
func (s *Store) ListToolDefinitions(ctx context.Context) ([]model.ToolDefinition, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+toolDefinitionColumns+`
		FROM tool_definitions ORDER BY tier, category, name`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.ToolDefinition{}
	for rows.Next() {
		d, err := scanToolDefinition(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, mapErr(rows.Err())
}

// GetToolDefinitionBySlug resolves a registry slug (used by the red-team
// arsenal native adapter) to its tool definition.
func (s *Store) GetToolDefinitionBySlug(ctx context.Context, slug string) (*model.ToolDefinition, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+toolDefinitionColumns+`
		FROM tool_definitions WHERE slug=$1`, slug)
	d, err := scanToolDefinition(row)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// GetToolDefinitionByOpenCodeName resolves a gate tool name to its risk tier.
func (s *Store) GetToolDefinitionByOpenCodeName(ctx context.Context, name string) (*model.ToolDefinition, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+toolDefinitionColumns+`
		FROM tool_definitions WHERE opencode_name=$1`, name)
	d, err := scanToolDefinition(row)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// ListToolDefinitionsByIDs returns the task's snapshot definitions.
func (s *Store) ListToolDefinitionsByIDs(ctx context.Context, ids []uuid.UUID) ([]model.ToolDefinition, error) {
	if len(ids) == 0 {
		return []model.ToolDefinition{}, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT `+toolDefinitionColumns+`
		FROM tool_definitions WHERE id = ANY($1) ORDER BY tier, category, name`, ids)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.ToolDefinition{}
	for rows.Next() {
		d, err := scanToolDefinition(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, mapErr(rows.Err())
}

// ListEngagementTools returns every definition with its effective toggle.
func (s *Store) ListEngagementTools(ctx context.Context, engagementID uuid.UUID) ([]model.EngagementTool, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.name, d.slug, d.opencode_name, d.category, d.tier, d.binary_or_mcp,
		       d.invocation, d.requires_network, d.default_enabled, d.risk_tier, d.note,
		       d.created_at, d.updated_at, COALESCE(s.enabled, d.default_enabled) AS enabled
		FROM tool_definitions d
		LEFT JOIN engagement_tool_settings s
		  ON s.tool_id=d.id AND s.engagement_id=$1
		ORDER BY d.tier, d.category, d.name`, engagementID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.EngagementTool{}
	for rows.Next() {
		var d model.EngagementTool
		var inv []byte
		if err := rows.Scan(&d.ID, &d.Name, &d.Slug, &d.OpenCodeName, &d.Category, &d.Tier,
			&d.BinaryOrMCP, &inv, &d.RequiresNetwork, &d.DefaultEnabled, &d.RiskTier, &d.Note,
			&d.CreatedAt, &d.UpdatedAt, &d.Enabled); err != nil {
			return nil, mapErr(err)
		}
		d.Invocation = jsonOrEmpty(inv)
		out = append(out, d)
	}
	return out, mapErr(rows.Err())
}

// SetEngagementTools replaces the engagement's explicit overrides.
func (s *Store) SetEngagementTools(ctx context.Context, engagementID uuid.UUID, enabledIDs []uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return mapErr(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM engagement_tool_settings WHERE engagement_id=$1`, engagementID); err != nil {
		return mapErr(err)
	}
	// Persist an explicit true/false for every selectable definition so a
	// disabled default does not fall back to default_enabled=true.
	if _, err := tx.Exec(ctx, `INSERT INTO engagement_tool_settings (engagement_id, tool_id, enabled)
		SELECT $1, d.id, d.id = ANY($2::uuid[])
		FROM tool_definitions d WHERE d.tier <= 2`, engagementID, enabledIDs); err != nil {
		return mapErr(err)
	}
	return mapErr(tx.Commit(ctx))
}

// EnabledToolIDsForEngagement resolves defaults + overrides to a stable list.
func (s *Store) EnabledToolIDsForEngagement(ctx context.Context, engagementID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id FROM tool_definitions d
		LEFT JOIN engagement_tool_settings s ON s.tool_id=d.id AND s.engagement_id=$1
		WHERE COALESCE(s.enabled, d.default_enabled)=true AND d.tier <= 2
		ORDER BY d.tier, d.category, d.name`, engagementID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, id)
	}
	return out, mapErr(rows.Err())
}

// ParseToolIDs decodes tasks.tool_ids.
func ParseToolIDs(raw json.RawMessage) []uuid.UUID {
	var ids []uuid.UUID
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &ids)
	}
	return ids
}

// MarshalToolIDs encodes a task snapshot.
func MarshalToolIDs(ids []uuid.UUID) json.RawMessage {
	if ids == nil {
		ids = []uuid.UUID{}
	}
	b, _ := json.Marshal(ids)
	return b
}

const mcpColumns = `id, name, transport, connection, enabled, allowed_agent_roles,
	risk_tier, note, created_at, updated_at`

func scanMCP(row Scanner) (model.MCPServerConfig, error) {
	var m model.MCPServerConfig
	var conn, roles []byte
	if err := row.Scan(&m.ID, &m.Name, &m.Transport, &conn, &m.Enabled, &roles,
		&m.RiskTier, &m.Note, &m.CreatedAt, &m.UpdatedAt); err != nil {
		return m, mapErr(err)
	}
	m.Connection = jsonOrEmpty(conn)
	m.AllowedAgentRoles = jsonOrEmpty(roles)
	return m, nil
}

// ListMCPServers returns all custom MCP server configs.
func (s *Store) ListMCPServers(ctx context.Context) ([]model.MCPServerConfig, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+mcpColumns+` FROM mcp_server_configs ORDER BY name`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.MCPServerConfig{}
	for rows.Next() {
		m, err := scanMCP(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, mapErr(rows.Err())
}

// GetMCPServer loads one config.
func (s *Store) GetMCPServer(ctx context.Context, id uuid.UUID) (*model.MCPServerConfig, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+mcpColumns+` FROM mcp_server_configs WHERE id=$1`, id)
	m, err := scanMCP(row)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// ListMCPServersForRole returns enabled servers whose allowed roles include role.
func (s *Store) ListMCPServersForRole(ctx context.Context, role string) ([]model.MCPServerConfig, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+mcpColumns+`
		FROM mcp_server_configs
		WHERE enabled=true AND allowed_agent_roles ? $1
		ORDER BY name`, role)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.MCPServerConfig{}
	for rows.Next() {
		m, err := scanMCP(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, mapErr(rows.Err())
}

// CreateMCPServerParams is the create payload.
type CreateMCPServerParams struct {
	Name              string
	Transport         string
	Connection        json.RawMessage
	Enabled           bool
	AllowedAgentRoles json.RawMessage
	RiskTier          string
	Note              string
}

// CreateMCPServer inserts a custom server config.
func (s *Store) CreateMCPServer(ctx context.Context, p CreateMCPServerParams) (*model.MCPServerConfig, error) {
	if len(p.Connection) == 0 {
		p.Connection = json.RawMessage("{}")
	}
	if len(p.AllowedAgentRoles) == 0 {
		p.AllowedAgentRoles = json.RawMessage(`["worker"]`)
	}
	row := s.pool.QueryRow(ctx, `INSERT INTO mcp_server_configs
		(name, transport, connection, enabled, allowed_agent_roles, risk_tier, note)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+mcpColumns,
		p.Name, p.Transport, []byte(p.Connection), p.Enabled, []byte(p.AllowedAgentRoles), p.RiskTier, p.Note)
	m, err := scanMCP(row)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// MCPServerUpdate is a partial update.
type MCPServerUpdate struct {
	Name              *string
	Transport         *string
	Connection        *json.RawMessage
	Enabled           *bool
	AllowedAgentRoles *json.RawMessage
	RiskTier          *string
	Note              *string
}

// UpdateMCPServer updates a config.
func (s *Store) UpdateMCPServer(ctx context.Context, id uuid.UUID, u MCPServerUpdate) (*model.MCPServerConfig, error) {
	var conn, roles []byte
	if u.Connection != nil {
		conn = []byte(*u.Connection)
	}
	if u.AllowedAgentRoles != nil {
		roles = []byte(*u.AllowedAgentRoles)
	}
	row := s.pool.QueryRow(ctx, `UPDATE mcp_server_configs SET
		name=COALESCE($2,name), transport=COALESCE($3,transport), connection=COALESCE($4,connection),
		enabled=COALESCE($5,enabled), allowed_agent_roles=COALESCE($6,allowed_agent_roles),
		risk_tier=COALESCE($7,risk_tier), note=COALESCE($8,note)
		WHERE id=$1 RETURNING `+mcpColumns,
		id, u.Name, u.Transport, conn, u.Enabled, roles, u.RiskTier, u.Note)
	m, err := scanMCP(row)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// DeleteMCPServer removes a config.
func (s *Store) DeleteMCPServer(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM mcp_server_configs WHERE id=$1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// MCPToolRisk resolves a custom MCP server's risk tier from a tool name. The
// exact tool naming is opencode-owned; match the longest server-name prefix so
// reclassified servers work without coupling to one separator.
func (s *Store) MCPToolRisk(ctx context.Context, toolName string) (string, bool) {
	servers, err := s.ListMCPServers(ctx)
	if err != nil {
		return "", false
	}
	best := ""
	risk := ""
	for _, m := range servers {
		if m.Name != "" && len(m.Name) >= len(best) &&
			(toolName == m.Name || len(toolName) > len(m.Name) &&
				(toolName[:len(m.Name)] == m.Name || containsSeparator(toolName, m.Name))) {
			best = m.Name
			risk = m.RiskTier
		}
	}
	return risk, best != ""
}

func containsSeparator(tool, server string) bool {
	if len(tool) <= len(server) {
		return false
	}
	rest := tool[len(server):]
	return rest[0] == '_' || rest[0] == '.' || rest[0] == '-' || rest[0] == '/'
}

var _ = fmt.Sprintf
