-- Demo seed. Everything is labelled "DEMO -" and can be deleted by re-running.
-- Requires migrations through 0008 and HACKBOT_DATABASE_URL.
DO $seed$
DECLARE
    eng uuid; prof uuid; task uuid;
    a_domain uuid; a_sub uuid; a_svc uuid; a_login uuid; a_users uuid;
    s_plan uuid; s_w1 uuid; s_w2 uuid;
    n_goal uuid; n_i1 uuid; n_i2 uuid;
    n_f1 uuid; n_f2 uuid; n_f3 uuid;
    n_nf1 uuid; n_nf2 uuid; n_nf3 uuid;
    e1 uuid; e2 uuid; e3 uuid;
    tc1 uuid; tc2 uuid; tc3 uuid;
BEGIN
    DELETE FROM engagements WHERE name LIKE 'DEMO - %';
    DELETE FROM llm_profiles WHERE name LIKE 'DEMO - %';
    DELETE FROM approval_rules WHERE name LIKE 'DEMO - %';

    INSERT INTO engagements (name, scope_rules)
    VALUES ('DEMO - Northwind Portal', '{
      "allowed_domains": ["demo.example", "*.demo.example"],
      "allowed_cidrs": [], "allowed_ports": [443],
      "allowed_schemes": ["https"],
      "denied_domains": [], "denied_cidrs": [], "denied_ports": []
    }'::jsonb)
    RETURNING id INTO eng;

    INSERT INTO llm_profiles (name, format, base_url, model, enabled)
    VALUES ('DEMO - offline demo model (disabled)', 'openai-compatible', 'http://127.0.0.1:1/v1', 'demo-model', false)
    RETURNING id INTO prof;

    INSERT INTO assets (engagement_id, type, value, parent_id, discovered_by) VALUES
      (eng, 'domain', 'demo.example', NULL, 'demo seed') RETURNING id INTO a_domain;
    INSERT INTO assets (engagement_id, type, value, parent_id, discovered_by) VALUES
      (eng, 'subdomain', 'portal.demo.example', a_domain, 'demo seed') RETURNING id INTO a_sub;
    INSERT INTO assets (engagement_id, type, value, parent_id, discovered_by) VALUES
      (eng, 'service', 'https://portal.demo.example', a_sub, 'demo seed') RETURNING id INTO a_svc;
    INSERT INTO assets (engagement_id, type, value, parent_id, discovered_by) VALUES
      (eng, 'endpoint', 'https://portal.demo.example/api/login', a_svc, 'demo seed') RETURNING id INTO a_login;
    INSERT INTO assets (engagement_id, type, value, parent_id, discovered_by) VALUES
      (eng, 'endpoint', 'https://portal.demo.example/api/users', a_svc, 'demo seed') RETURNING id INTO a_users;

    INSERT INTO tasks (engagement_id, goal, status, llm_profile_id, budget_tokens, budget_turns,
                       tokens_used, turns_used, max_workers, worker_rotation_enabled, error,
                       started_at, finished_at)
    VALUES (eng,
      'DEMO: map the Northwind portal, confirm the debug/config exposure and the permissive CORS policy, and stop after evidence-backed findings.',
      'completed', prof, 200000, 40, 8421, 7, 2, false, '',
      now() - interval '42 minutes', now() - interval '24 minutes')
    RETURNING id INTO task;

    INSERT INTO task_profiles (task_id, agent_role, llm_profile_id) VALUES
      (task, 'planner', prof), (task, 'worker', prof);
    INSERT INTO task_llm_profiles (task_id, position, llm_profile_id) VALUES (task, 0, prof);

    INSERT INTO sessions (task_id, agent_role, model_profile, llm_profile_id, status, opencode_session_id, started_at, ended_at)
    VALUES (task, 'planner', 'demo-model', prof, 'completed', 'demo-planner-1',
            now() - interval '42 minutes', now() - interval '39 minutes') RETURNING id INTO s_plan;
    INSERT INTO sessions (task_id, agent_role, model_profile, llm_profile_id, parent_session_id, intent_node_id, status, opencode_session_id, started_at, ended_at)
    SELECT task, 'worker', 'demo-model', prof, s_plan, NULL, 'completed', 'demo-worker-1',
           now() - interval '38 minutes', now() - interval '29 minutes' RETURNING id INTO s_w1;
    INSERT INTO sessions (task_id, agent_role, model_profile, llm_profile_id, parent_session_id, intent_node_id, status, opencode_session_id, started_at, ended_at)
    SELECT task, 'worker', 'demo-model', prof, s_plan, NULL, 'completed', 'demo-worker-2',
           now() - interval '31 minutes', now() - interval '24 minutes' RETURNING id INTO s_w2;

    INSERT INTO exploration_nodes (task_id, type, content, created_at)
    VALUES (task, 'goal', '{"goal":"Map the DEMO Northwind portal and verify low-risk exposures"}'::jsonb, now() - interval '42 minutes') RETURNING id INTO n_goal;
    INSERT INTO exploration_nodes (task_id, type, content, created_at)
    VALUES (task, 'intent', ('{"goal":"Enumerate the public login and user API surface","rationale":"The portal login is the only documented entry point","asset_ids":["' || a_login::text || '"]}')::jsonb, now() - interval '38 minutes') RETURNING id INTO n_i1;
    INSERT INTO exploration_nodes (task_id, type, content, created_at)
    VALUES (task, 'intent', ('{"goal":"Check whether the debug/config endpoint is exposed without authentication","rationale":"A build banner hinted at /debug","asset_ids":["' || a_users::text || '"]}')::jsonb, now() - interval '31 minutes') RETURNING id INTO n_i2;
    INSERT INTO exploration_nodes (task_id, type, content, created_at)
    VALUES (task, 'fact', '{"claim":"The API returns Access-Control-Allow-Origin: * and allows credentials on the login response."}'::jsonb, now() - interval '28 minutes') RETURNING id INTO n_f1;
    INSERT INTO exploration_nodes (task_id, type, content, created_at)
    VALUES (task, 'fact', '{"claim":"GET /debug/config returns build metadata and internal service names without authentication."}'::jsonb, now() - interval '26 minutes') RETURNING id INTO n_f2;
    INSERT INTO exploration_nodes (task_id, type, content, created_at)
    VALUES (task, 'fact', '{"claim":"The login response omits HSTS and Content-Security-Policy headers."}'::jsonb, now() - interval '27 minutes') RETURNING id INTO n_f3;
    INSERT INTO exploration_nodes (task_id, type, content, created_at)
    VALUES (task, 'finding', '{"title":"DEMO - Unauthenticated debug configuration endpoint","severity":"high"}'::jsonb, now() - interval '25 minutes') RETURNING id INTO n_nf1;
    INSERT INTO exploration_nodes (task_id, type, content, created_at)
    VALUES (task, 'finding', '{"title":"DEMO - Permissive CORS with credentials","severity":"medium"}'::jsonb, now() - interval '26 minutes') RETURNING id INTO n_nf2;
    INSERT INTO exploration_nodes (task_id, type, content, created_at)
    VALUES (task, 'finding', '{"title":"DEMO - Missing security headers on login","severity":"low"}'::jsonb, now() - interval '26 minutes') RETURNING id INTO n_nf3;

    INSERT INTO exploration_edges (from_node_id, to_node_id, kind) VALUES
      (n_goal, n_i1, 'spawns'), (n_goal, n_i2, 'spawns'),
      (n_i1, n_f1, 'yields'), (n_i1, n_f3, 'yields'), (n_i2, n_f2, 'yields'),
      (n_i1, n_nf2, 'proves'), (n_i1, n_nf3, 'proves'), (n_i2, n_nf1, 'proves');

    INSERT INTO anchors (node_id, asset_id) VALUES
      (n_i1, a_login), (n_i2, a_users), (n_f1, a_login), (n_f2, a_users),
      (n_f3, a_login), (n_nf1, a_users), (n_nf2, a_login), (n_nf3, a_login);

    INSERT INTO evidence (task_id, request, response, method, url, status_code, sha256, size_bytes, source, captured_at)
    VALUES (task,
      '{"method":"GET","url":"https://portal.demo.example/api/login","headers":{"accept":"application/json"},"body":null}'::jsonb,
      '{"status":200,"headers":{"content-type":"text/html","access-control-allow-origin":"*","access-control-allow-credentials":"true"},"body":"<html><title>Northwind Portal</title>..."}'::jsonb,
      'GET', 'https://portal.demo.example/api/login', 200,
      '4c1f9e2a0b7d6e3f8a5c2d1e9f0b7a6c4d3e2f1a0b9c8d7e6f5a4b3c2d1e0f9a', 812, 'tool', now() - interval '28 minutes') RETURNING id INTO e1;
    INSERT INTO evidence (task_id, request, response, method, url, status_code, sha256, size_bytes, source, captured_at)
    VALUES (task,
      '{"method":"GET","url":"https://portal.demo.example/debug/config","headers":{"accept":"application/json"},"body":null}'::jsonb,
      '{"status":200,"headers":{"content-type":"application/json"},"body":"{\"build\":\"2026.12.1\",\"services\":[\"billing\",\"identity\",\"search\"]}"}'::jsonb,
      'GET', 'https://portal.demo.example/debug/config', 200,
      '9b2e7d1c4a6f8e0d3c5b7a9f1e2d4c6b8a0f2e4d6c8b1a3f5e7d9c0b2a4f6e8d', 244, 'tool', now() - interval '25 minutes') RETURNING id INTO e2;
    INSERT INTO evidence (task_id, request, response, method, url, status_code, sha256, size_bytes, source, captured_at)
    VALUES (task,
      '{"method":"GET","url":"https://portal.demo.example/api/users","headers":{"accept":"application/json"},"body":null}'::jsonb,
      '{"status":200,"headers":{"content-type":"application/json"},"body":"[]"}'::jsonb,
      'GET', 'https://portal.demo.example/api/users', 200,
      '2f4d6b8a0c1e3f5a7b9d1c3e5f7a9b0c2d4e6f8a1b3c5d7e9f0a2b4c6d8e0f1a', 36, 'tool', now() - interval '30 minutes') RETURNING id INTO e3;

    INSERT INTO findings (task_id, node_id, title, severity, poc, evidence_id, status, created_at, updated_at)
    VALUES (task, n_nf1, 'DEMO - Unauthenticated debug configuration endpoint', 'high',
      '{"curl":"curl -s https://portal.demo.example/debug/config"}'::jsonb, e2, 'verified',
      now() - interval '25 minutes', now() - interval '25 minutes');
    INSERT INTO findings (task_id, node_id, title, severity, poc, evidence_id, status, created_at, updated_at)
    VALUES (task, n_nf2, 'DEMO - Permissive CORS with credentials', 'medium',
      '{"curl":"curl -sI https://portal.demo.example/api/login"}'::jsonb, e1, 'verified',
      now() - interval '26 minutes', now() - interval '26 minutes');
    INSERT INTO findings (task_id, node_id, title, severity, poc, evidence_id, status, created_at, updated_at)
    VALUES (task, n_nf3, 'DEMO - Missing security headers on login', 'low',
      '{"curl":"curl -sI https://portal.demo.example/api/login"}'::jsonb, e1, 'unverified',
      now() - interval '26 minutes', now() - interval '26 minutes');

    INSERT INTO tool_calls (session_id, tool_name, input, output, approved, status, target, evidence_id, finished_at, created_at)
    VALUES (s_w1, 'hackbot_http_request',
      '{"method":"GET","url":"https://portal.demo.example/api/login","headers":{"accept":"application/json"}}'::jsonb,
      '{"status":200,"body":"<html>Northwind Portal</html>"}'::jsonb, true, 'completed',
      'https://portal.demo.example/api/login', e1, now() - interval '28 minutes', now() - interval '28 minutes') RETURNING id INTO tc1;
    INSERT INTO tool_calls (session_id, tool_name, input, output, approved, status, target, evidence_id, finished_at, created_at)
    VALUES (s_w2, 'hackbot_http_request',
      '{"method":"GET","url":"https://portal.demo.example/debug/config","headers":{"accept":"application/json"}}'::jsonb,
      '{"status":200,"body":"{\"build\":\"2026.12.1\"}"}'::jsonb, true, 'completed',
      'https://portal.demo.example/debug/config', e2, now() - interval '25 minutes', now() - interval '25 minutes') RETURNING id INTO tc2;
    INSERT INTO tool_calls (session_id, tool_name, input, output, approved, status, target, evidence_id, finished_at, created_at)
    VALUES (s_w1, 'hackbot_http_request',
      '{"method":"GET","url":"https://portal.demo.example/api/users","headers":{"accept":"application/json"}}'::jsonb,
      '{"status":200,"body":"[]"}'::jsonb, true, 'completed',
      'https://portal.demo.example/api/users', e3, now() - interval '30 minutes', now() - interval '30 minutes') RETURNING id INTO tc3;

    INSERT INTO approvals (tool_call_id, rule_matched, decided_by, decided_by_user, decision, reason, decided_at, created_at)
    VALUES (tc1, 'DEMO - auto approve safe reads', 'rule', NULL, 'approved', 'auto-approved by rule DEMO - auto approve safe reads', now() - interval '28 minutes', now() - interval '28 minutes');
    INSERT INTO approvals (tool_call_id, rule_matched, decided_by, decided_by_user, decision, reason, decided_at, created_at)
    VALUES (tc2, NULL, 'human', 'demo-operator', 'approved', 'demo operator approved the debug check', now() - interval '26 minutes', now() - interval '26 minutes');
    INSERT INTO approvals (tool_call_id, rule_matched, decided_by, decided_by_user, decision, reason, decided_at, created_at)
    VALUES (tc3, 'DEMO - auto approve safe reads', 'rule', NULL, 'approved', 'auto-approved by rule DEMO - auto approve safe reads', now() - interval '30 minutes', now() - interval '30 minutes');

    INSERT INTO approval_rules
      (name, priority, match_type, pattern, pattern_jsonb, tool_pattern, effect,
       auto_decision, engagement_id, created_by)
    VALUES
      ('DEMO - auto approve safe reads', 100, 'string', 'GET https://portal.demo.example',
       to_jsonb('GET https://portal.demo.example'::text), 'hackbot_http_request', 'auto_approve',
       'approve', eng, 'demo-seed'),
      ('DEMO - require write review', 10, 'string', 'POST https://portal.demo.example',
       to_jsonb('POST https://portal.demo.example'::text), 'hackbot_http_request', 'require_approval',
       NULL, eng, 'demo-seed'),
      ('DEMO - deny destructive', 1, 'string', 'DELETE https://portal.demo.example',
       to_jsonb('DELETE https://portal.demo.example'::text), 'hackbot_http_request', 'deny',
       'deny', eng, 'demo-seed');

    INSERT INTO llm_usage (task_id, session_id, tokens, turns) VALUES
      (task, s_plan, 2100, 2), (task, s_w1, 4500, 3), (task, s_w2, 1821, 2);

    INSERT INTO task_messages (task_id, role, content)
    VALUES (task, 'agent', 'DEMO DATA: the debug endpoint returned build metadata and the login response had permissive CORS. Three evidence-backed findings were recorded for the demo.');

    RAISE NOTICE 'DEMO engagement seeded: %', eng;
END
$seed$;
