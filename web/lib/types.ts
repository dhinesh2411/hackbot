export type UUID = string;

export interface Engagement {
  id: UUID; name: string; scope_rules: Record<string, unknown>;
  coverage_profile?: "quick" | "standard" | "deep";
  created_at: string; updated_at: string;
}
export interface Asset {
  id: UUID; engagement_id: UUID; type: string; value: string;
  parent_id: UUID | null; discovered_by: string; created_at: string;
  tested?: boolean; findings_count?: number; last_activity_at?: string | null;
}
export interface Task {
  id: UUID; engagement_id: UUID; goal: string; status: string;
  llm_profile_id: UUID | null; budget_tokens: number; budget_turns: number;
  tokens_used: number; turns_used: number; max_workers: number;
  worker_rotation_enabled: boolean; campaign_id: string | null; red_team_activity_id?: UUID | null; incident_notes: string;
  approval_mode: string; tool_ids: string[];
  error: string; started_at: string | null;
  finished_at: string | null; created_at: string; updated_at: string;
}
export interface TaskDetail extends Task {
  role_profiles?: Record<string, UUID>;
  findings_count?: number; pending_approvals?: number; session_count?: number;
  coverage_total: number; coverage_tested: number; coverage_percent: number;
  matrix_total?: number; matrix_tested?: number; matrix_percent?: number;
}
export interface SessionDebug {
  session_id: UUID; system_prompt: string; user_prompt: string;
  tools: Array<{ name: string; source: string; risk?: string }>;
  skills: Array<{ id: UUID; name: string; source: string }>;
  model: string; created_at: string;
}
export interface Skill {
  id: UUID; name: string; description: string; source: string;
  content?: string; files?: Array<{ name: string; content: string }>;
  tags?: string[]; category?: string; license?: string; version?: string;
  enabled?: boolean; content_chars?: number; content_sha256?: string;
  source_path?: string; pack?: string;
  created_at: string; updated_at: string;
}
export interface SkillPolicy {
  id?: UUID; engagement_id: UUID; mode: "manual" | "auto" | "off";
  max_worker: number; max_planner: number; max_reporter: number;
  max_chars: number; include: string[]; exclude: string[];
}
export interface AgentDefinition {
  id: UUID; name: string; base_role: string; system_prompt: string;
  tool_ids: string[]; skill_ids: string[];
  llm_profile_id: UUID | null; created_by: string;
  created_at: string; updated_at: string;
}
export interface Session {
  id: UUID; task_id: UUID; agent_role: string; model_profile: string;
  parent_session_id: UUID | null; intent_node_id: UUID | null;
  opencode_session_id: string | null; status: string; error: string;
  started_at: string; ended_at: string | null;
}
export interface ToolCall {
  id: UUID; session_id: UUID; tool_name: string; input: unknown;
  output?: unknown; raw_event?: unknown; approved: boolean; status: string;
  target: string; scope_verdict?: unknown; evidence_id: UUID | null;
  error: string; started_at: string | null; finished_at: string | null;
  created_at: string;
}
export interface Approval {
  id: UUID; tool_call_id: UUID; rule_matched: string | null;
  decided_by: string | null; decided_by_user: string | null;
  decision: string; reason: string; expires_at: string | null;
  decided_at: string | null; created_at: string;
}
export interface ApprovalQueueItem extends Approval {
  tool_name: string; tool_input: unknown; target: string;
  tool_call_status: string; task_id: UUID; task_goal: string;
  engagement_id: UUID; engagement_name: string; session_id: UUID;
  agent_role: string;
}
export interface ApprovalRule {
  id: UUID; name: string; priority: number; match_type: string;
  pattern: string; pattern_jsonb: unknown; tool_pattern: string;
  effect: string; auto_decision: string | null; engagement_id: UUID | null;
  created_by: string; enabled: boolean; created_at: string;
}
export interface Finding {
  id: UUID; task_id: UUID; node_id: UUID | null; title: string;
  severity: string; poc: unknown; evidence_id: UUID | null; status: string;
  technique_ids: string[]; incident_notes: string; detected: string; assigned_to: string;
  endpoint?: string; method?: string; path?: string;
  cvss_vector?: string; cvss_score?: number | null; vrt?: string; cwe?: string; remediation?: string;
  verification_status?: string; verification_reason?: string;
  created_at: string; updated_at: string;
}
export interface FindingDetail extends Finding { evidence?: Evidence }
export interface EvidenceAnnotation {
  x: number; y: number; w: number; h: number; label: string; color: string;
}
export interface Evidence {
  id: UUID; task_id: UUID | null; request: unknown; response: unknown;
  method: string; url: string; status_code: number | null; sha256: string;
  size_bytes: number; source: string; annotations?: EvidenceAnnotation[]; captured_at: string;
}
export interface HumanPOC {
  finding_id: UUID; url: string; method: string; cvss: string; cvss_vector: string;
  description: string; impact: string; steps: string[]; curl: string;
  remediation: string; verification: string; verified: boolean;
}
export interface EngagementMemory {
  id: UUID; engagement_id: UUID; task_id: UUID | null; finding_id: UUID | null;
  kind: string; title: string; content: string; tags: string[];
  created_by: string; created_at: string;
}
export interface OOBToken {
  id: UUID; task_id: UUID; token: string; url: string; label: string;
  hits: number; expires_at: string | null; created_at: string;
}
export interface OOBHit {
  id: UUID; token_id: UUID; token: string; method: string; path: string;
  query: string; headers: Record<string, string[]>; body: string;
  remote_addr: string; created_at: string;
}
export interface ProcessingNode {
  id: UUID; task_id: UUID; type: string; content: unknown;
  technique_ids: string[]; incident_notes: string; detected: string; created_at: string;
}
export interface ExplorationEdge {
  from_node_id: UUID; to_node_id: UUID; kind: string; created_at: string;
}
export interface Anchor { node_id: UUID; asset_id: UUID; created_at: string }
export interface Graph { nodes: ProcessingNode[]; edges: ExplorationEdge[]; anchors: Anchor[] }
export interface LLMProfile {
  id: UUID; name: string; format: string; base_url: string; model: string;
  api_key_last4: string; has_api_key: boolean; extra_headers: Record<string, string>;
  enabled: boolean; created_at: string; updated_at: string;
}
export interface TaskLLMProfile {
  profile_id: UUID; name: string; format: string; base_url: string;
  model: string; enabled: boolean;
}
export interface TaskLLMConfig {
  task_id: UUID; planner: TaskLLMProfile | null; worker: TaskLLMProfile | null;
  reporter: TaskLLMProfile | null; worker_profiles: TaskLLMProfile[];
  worker_rotation_enabled: boolean;
}
export interface FindingRetest {
  id: UUID; finding_id: UUID; session_id: UUID | null;
  verdict: string | null; evidence_id: UUID | null; notes: string;
  status: string; created_at: string; finished_at: string | null;
}
export interface Replay {
  id: UUID; task_id: UUID; evidence_id: UUID; finding_id: UUID | null;
  session_id: UUID | null; tool_call_id: UUID | null; status: string;
  result_evidence_id: UUID | null;
  target_principal_id?: UUID | null;
  diff?: { original_status?: number; replay_status?: number; status_match?: boolean; original_bytes?: number; replay_bytes?: number; length_delta?: number; body_hash_match?: boolean; body_similarity?: number } | null;
  error: string;
  created_at: string; finished_at: string | null;
}
export interface CoverageAnchor {
  asset_id: UUID; node_id: UUID; node_type: string; content: unknown;
  task_id: UUID; task_goal: string;
}
export interface CoverageGraph {
  assets: Asset[]; anchors: CoverageAnchor[]; findings: Finding[];
}
export interface LLMUsage {
  id: UUID; task_id: UUID; session_id: UUID; tokens: number; turns: number;
  created_at: string;
}
export interface UsageResponse {
  task_id: UUID; items: LLMUsage[];
  totals: { tokens: number; turns: number };
  budget: {
    tokens: number; turns: number; remaining_tokens: number | null;
    remaining_turns: number | null; unlimited: boolean;
  };
}
export interface LogEntry {
  seq?: number; time: string; level: string; message: string;
  attrs?: Record<string, unknown>;
}
export interface TaskMessage {
  id: UUID; task_id: UUID; role: string; content: string; created_at: string;
}
export interface RedTeamPhase {
  phase: string; goal: string; technique_ids: string[]; tool_slugs?: string[]; status: string;
}
export interface RedTeamActivity {
  id: UUID; engagement_id: UUID; name: string; objective: string;
  adversary_profile: string; rules_of_engagement: string; authorization_ref: string;
  phases: RedTeamPhase[]; status: string; created_by: string; created_at: string; updated_at: string;
}
export interface RedTeamActivityDetail extends RedTeamActivity { tasks: Task[] }

export interface ArsenalItem {
  slug: string; name: string; category: string; category_label: string;
  section: number; subcategory: string; phase: string;
  kind: "tool" | "framework" | "resource" | string;
  adapter: "native" | "external" | "reference" | string;
  tool_slug: string; registry_tier: number; risk_tier: string; description: string; url: string;
  tags: string[]; techniques: string[]; source: string;
}
export interface ArsenalFacet { value: string; label?: string; count: number }
export interface ArsenalFacets {
  total: number; categories: ArsenalFacet[]; phases: ArsenalFacet[];
  kinds: ArsenalFacet[]; adapters: ArsenalFacet[]; native: number;
}
export interface ArsenalResponse extends ListResponse<ArsenalItem> {
  facets: ArsenalFacets; source: string;
}
export interface RedTeamTemplate {
  id: string; name: string; description: string;
  phases: Array<{ phase: string; goal: string; technique_ids: string[]; categories: string[]; tool_slugs: string[] }>;
}

export interface H1Report {
  id: number; program: string; title: string; severity: string;
  weakness: string; snippet: string; url: string;
}
export interface H1SearchResponse { enabled: boolean; query: string; items: H1Report[] }

export interface ListResponse<T> {
  items: T[]; total: number; limit?: number; offset?: number;
}
export interface ScopeRules {
  allowed_domains?: string[]; allowed_cidrs?: string[]; allowed_ports?: number[];
  denied_domains?: string[]; denied_cidrs?: string[]; denied_ports?: number[];
  allowed_schemes?: string[];
  allowed_path_prefixes?: string[]; denied_path_prefixes?: string[];
}

export interface ToolDefinition {
  id: UUID; name: string; slug: string; opencode_name: string;
  category: string; tier: number; binary_or_mcp: string; invocation: unknown;
  requires_network: boolean; default_enabled: boolean;
  risk_tier: string; note: string; created_at: string; updated_at: string;
}
export interface EngagementTool extends ToolDefinition { enabled: boolean; }
export interface MCPServerConfig {
  id: UUID; name: string; transport: string; connection: unknown; enabled: boolean;
  allowed_agent_roles: string[]; risk_tier: string; note: string;
  created_at: string; updated_at: string;
}
export interface ScopePreviewAsset {
  id: UUID; type: string; value: string; in_scope: boolean; reason: string;
}
export interface ScopePreview {
  engagement_id: UUID; included: number; excluded: number; empty: boolean;
  assets_total: number; assets_in: number; assets_out: number;
  assets: ScopePreviewAsset[];
}

export interface ProfileHealth {
  id: UUID; name: string; format: string; model: string; enabled: boolean;
  last_success_at: string | null; last_error_at: string | null;
  last_error: string; recent_calls: number; recent_fails: number; error_rate: number;
}
export interface TaskHealth {
  id: UUID; goal: string; status: string; error: string;
  tokens_used: number; budget_tokens: number; turns_used: number; budget_turns: number;
  burn_tokens_per_min: number; burn_turns_per_hour: number;
  active_sessions: number; pending_approvals: number; updated_at: string;
}
export interface OperatorHealth {
  generated_at: string; db_ok: boolean; profiles: ProfileHealth[];
  tasks: TaskHealth[]; active_sessions: number; pending_approvals: number;
  running_tasks: number; stalled_tasks: number;
}

export interface Campaign {
  id: UUID; name: string; objective: string; status: string;
  created_by: string; created_at: string; updated_at: string;
}
export interface CampaignDetail extends Campaign {
  tasks: Task[]; findings: FindingDetail[]; nodes: ProcessingNode[];
}
export interface User {
  id: UUID; username: string; role: string; enabled: boolean;
  created_at: string; updated_at: string;
}
export interface AuditLog {
  id: UUID; actor: string; role: string; method: string; path: string; status: number;
  resource_type: string; resource_id: string; remote: string;
  detail: unknown; created_at: string;
}
export interface AttackTechnique {
  id: string; name: string; tactics: string[]; stage: string;
}
export interface AttackCatalog {
  items: AttackTechnique[]; stages: string[]; total: number;
}

export interface Principal {
  id: UUID; engagement_id: UUID; name: string; role_label: string;
  auth_method: string; login_macro: Array<Record<string, unknown>>; created_at: string;
  login_macro_steps?: number;
  login_url: string; login_strategy: string;
  success_selector: string; success_url_contains: string; failure_selector: string;
  auto_login: boolean;
  username_field: string; password_field: string; token_json_path: string;
  session_ttl_seconds: number; token_storage_key: string;
  header_names: string[] | null;
  has_username: boolean; has_password: boolean; has_totp: boolean;
}
export interface PrincipalSession {
  id: UUID; principal_id: UUID; captured_at: string; expires_at: string | null;
  status: string; last_used_at: string | null; login_count: number;
}
export interface PrincipalLoginEvent {
  task_id: UUID | null; strategy: string; result: string; reason: string; created_at: string;
}

export interface Endpoint { id: UUID; engagement_id: UUID; host: string; asset_id: UUID | null; method: string; path: string; params: unknown; auth_required: boolean; detected_tech: string; source: string; first_seen: string; last_seen: string }
export interface EndpointTest { id: UUID; endpoint_id: UUID; vulnerability_class: string; principal_id: UUID | null; result: string; evidence_id: UUID | null; tested_at: string }
