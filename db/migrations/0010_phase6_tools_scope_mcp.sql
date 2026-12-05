-- Phase 6: tool registry, per-engagement toolset, task approval mode,
-- custom MCP server configs. Scope URL-path prefixes live inside the existing
-- engagements.scope_rules JSON (no schema change).

CREATE TABLE tool_definitions (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name             text NOT NULL,
    slug             text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9_]+$'),
    opencode_name    text NOT NULL UNIQUE CHECK (opencode_name ~ '^[a-z0-9_]+$'),
    category         text NOT NULL CHECK (category IN
                       ('recon','web_probe','fuzzing','vuln_scan','injection','js_analysis','tls','misc')),
    tier             integer NOT NULL DEFAULT 1 CHECK (tier BETWEEN 1 AND 3),
    binary_or_mcp    text NOT NULL CHECK (binary_or_mcp IN ('local_binary','mcp_server')),
    invocation       jsonb NOT NULL DEFAULT '{}'::jsonb,
    requires_network boolean NOT NULL DEFAULT true,
    default_enabled  boolean NOT NULL DEFAULT false,
    risk_tier        text NOT NULL DEFAULT 'needs_approval'
                       CHECK (risk_tier IN ('safe','needs_approval','destructive')),
    note             text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER tool_definitions_touch BEFORE UPDATE ON tool_definitions
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE INDEX tool_definitions_category_idx ON tool_definitions (category, tier, name);

CREATE TABLE engagement_tool_settings (
    engagement_id uuid NOT NULL REFERENCES engagements(id) ON DELETE CASCADE,
    tool_id       uuid NOT NULL REFERENCES tool_definitions(id) ON DELETE CASCADE,
    enabled       boolean NOT NULL,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (engagement_id, tool_id)
);

ALTER TABLE tasks ADD COLUMN approval_mode text NOT NULL DEFAULT 'manual'
    CHECK (approval_mode IN ('manual','auto'));
ALTER TABLE tasks ADD COLUMN tool_ids jsonb NOT NULL DEFAULT '[]'::jsonb
    CHECK (jsonb_typeof(tool_ids) = 'array');

CREATE TABLE mcp_server_configs (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name                text NOT NULL UNIQUE CHECK (length(btrim(name)) BETWEEN 1 AND 120),
    transport           text NOT NULL CHECK (transport IN ('stdio','http','sse')),
    connection          jsonb NOT NULL DEFAULT '{}'::jsonb,
    enabled             boolean NOT NULL DEFAULT false,
    allowed_agent_roles jsonb NOT NULL DEFAULT '["worker"]'::jsonb
                          CHECK (jsonb_typeof(allowed_agent_roles) = 'array'),
    risk_tier           text NOT NULL DEFAULT 'needs_approval'
                          CHECK (risk_tier IN ('safe','needs_approval','destructive')),
    note                text NOT NULL DEFAULT '',
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER mcp_server_configs_touch BEFORE UPDATE ON mcp_server_configs
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ── tier 1: default-enabled ────────────────────────────────────────────────
INSERT INTO tool_definitions (name, slug, opencode_name, category, tier, binary_or_mcp, invocation, default_enabled, risk_tier) VALUES
('httpx','httpx','hackbot_tool_httpx','web_probe',1,'local_binary','{"command":"httpx","args":["-u","{{target}}","-silent"]}',true,'safe'),
('katana','katana','hackbot_tool_katana','web_probe',1,'local_binary','{"command":"katana","args":["-u","{{target}}","-silent"]}',true,'safe'),
('waymore','waymore','hackbot_tool_waymore','recon',1,'local_binary','{"command":"waymore","args":["-i","{{target}}","-mode","U"]}',true,'safe'),
('subjs','subjs','hackbot_tool_subjs','js_analysis',1,'local_binary','{"command":"subjs","args":["-i","{{target}}"]}',true,'safe'),
('JSA','jsa','hackbot_tool_jsa','js_analysis',1,'local_binary','{"command":"jsa","args":["-u","{{target}}"]}',true,'safe'),
('xnLinkFinder','xnlinkfinder','hackbot_tool_xnlinkfinder','js_analysis',1,'local_binary','{"command":"xnLinkFinder","args":["-i","{{target}}"]}',true,'safe'),
('testssl','testssl','hackbot_tool_testssl','tls',1,'local_binary','{"command":"testssl.sh","args":["--quiet","{{target}}"]}',true,'safe'),
('ffuf','ffuf','hackbot_tool_ffuf','fuzzing',1,'local_binary','{"command":"ffuf","args":["-u","{{target}}/FUZZ","-w","/usr/share/seclists/Discovery/Web-Content/common.txt","-mc","200,204,301,302,307,401,403","-s"]}',true,'needs_approval'),
('arjun','arjun','hackbot_tool_arjun','fuzzing',1,'local_binary','{"command":"arjun","args":["-u","{{target}}"]}',true,'needs_approval'),
('nuclei','nuclei','hackbot_tool_nuclei','vuln_scan',1,'local_binary','{"command":"nuclei","args":["-u","{{target}}","-silent"]}',true,'needs_approval'),
('dalfox','dalfox','hackbot_tool_dalfox','injection',1,'local_binary','{"command":"dalfox","args":["url","{{target}}"]}',true,'destructive'),
('sqlmap','sqlmap','hackbot_tool_sqlmap','injection',1,'local_binary','{"command":"sqlmap","args":["-u","{{target}}","--batch","--level=2","--risk=1"]}',true,'destructive'),
('ghauri','ghauri','hackbot_tool_ghauri','injection',1,'local_binary','{"command":"ghauri","args":["-u","{{target}}","--batch"]}',true,'destructive'),
('TInjA','tinja','hackbot_tool_tinja','injection',1,'local_binary','{"command":"TInjA","args":["-u","{{target}}"]}',true,'destructive'),
('commix','commix','hackbot_tool_commix','injection',1,'local_binary','{"command":"commix","args":["--url={{target}}","--batch"]}',true,'destructive'),
('nomore403','nomore403','hackbot_tool_nomore403','misc',1,'local_binary','{"command":"nomore403","args":["-u","{{target}}"]}',true,'destructive'),
('Playwright Browser','playwright_browser','hackbot_browser','web_probe',1,'mcp_server','{"type":"builtin_browser"}',true,'needs_approval')
ON CONFLICT (slug) DO NOTHING;

-- ── tier 2: situational, off by default ────────────────────────────────────
INSERT INTO tool_definitions (name, slug, opencode_name, category, tier, binary_or_mcp, invocation, default_enabled, risk_tier, note) VALUES
('subfinder','subfinder','hackbot_tool_subfinder','recon',2,'local_binary','{"command":"subfinder","args":["-d","{{target}}","-silent"]}',false,'safe','Situational; enable per engagement.'),
('amass','amass','hackbot_tool_amass','recon',2,'local_binary','{"command":"amass","args":["enum","-d","{{target}}"]}',false,'needs_approval','Situational; enable per engagement.'),
('assetfinder','assetfinder','hackbot_tool_assetfinder','recon',2,'local_binary','{"command":"assetfinder","args":["--subs-only","{{target}}"]}',false,'safe','Situational; enable per engagement.'),
('gau','gau','hackbot_tool_gau','recon',2,'local_binary','{"command":"gau","args":["{{target}}"]}',false,'safe','Situational; enable per engagement.'),
('waybackurls','waybackurls','hackbot_tool_waybackurls','recon',2,'local_binary','{"command":"waybackurls","args":["{{target}}"]}',false,'safe','Situational; enable per engagement.'),
('gospider','gospider','hackbot_tool_gospider','web_probe',2,'local_binary','{"command":"gospider","args":["-s","{{target}}"]}',false,'safe','Situational; enable per engagement.'),
('hakrawler','hakrawler','hackbot_tool_hakrawler','web_probe',2,'local_binary','{"command":"hakrawler","args":["-url","{{target}}"]}',false,'safe','Situational; enable per engagement.'),
('whatweb','whatweb','hackbot_tool_whatweb','web_probe',2,'local_binary','{"command":"whatweb","args":["{{target}}"]}',false,'safe','Situational; enable per engagement.'),
('wafw00f','wafw00f','hackbot_tool_wafw00f','web_probe',2,'local_binary','{"command":"wafw00f","args":["{{target}}"]}',false,'safe','Situational; enable per engagement.'),
('sslscan','sslscan','hackbot_tool_sslscan','tls',2,'local_binary','{"command":"sslscan","args":["{{target}}"]}',false,'safe','Situational; enable per engagement.'),
('sslyze','sslyze','hackbot_tool_sslyze','tls',2,'local_binary','{"command":"sslyze","args":["{{target}}"]}',false,'safe','Situational; enable per engagement.'),
('nmap','nmap','hackbot_tool_nmap','recon',2,'local_binary','{"command":"nmap","args":["-sV","{{target}}"]}',false,'needs_approval','Situational; enable per engagement.'),
('masscan','masscan','hackbot_tool_masscan','recon',2,'local_binary','{"command":"masscan","args":["{{target}}","-p1-1000","--rate","1000"]}',false,'needs_approval','Situational; enable per engagement.'),
('feroxbuster','feroxbuster','hackbot_tool_feroxbuster','fuzzing',2,'local_binary','{"command":"feroxbuster","args":["-u","{{target}}","-w","/usr/share/seclists/Discovery/Web-Content/raft-small-words.txt","-q"]}',false,'needs_approval','Situational; enable per engagement.'),
('gobuster','gobuster','hackbot_tool_gobuster','fuzzing',2,'local_binary','{"command":"gobuster","args":["dir","-u","{{target}}","-w","/usr/share/seclists/Discovery/Web-Content/common.txt"]}',false,'needs_approval','Situational; enable per engagement.'),
('dirsearch','dirsearch','hackbot_tool_dirsearch','fuzzing',2,'local_binary','{"command":"dirsearch","args":["-u","{{target}}"]}',false,'needs_approval','Situational; enable per engagement.'),
('nikto','nikto','hackbot_tool_nikto','vuln_scan',2,'local_binary','{"command":"nikto","args":["-h","{{target}}"]}',false,'needs_approval','Situational; enable per engagement.'),
('wpscan','wpscan','hackbot_tool_wpscan','vuln_scan',2,'local_binary','{"command":"wpscan","args":["--url","{{target}}"]}',false,'needs_approval','Situational; enable per engagement.'),
('paramspider','paramspider','hackbot_tool_paramspider','recon',2,'local_binary','{"command":"paramspider","args":["-d","{{target}}"]}',false,'safe','Situational; enable per engagement.')
ON CONFLICT (slug) DO NOTHING;

-- ── tier 3: registered only; not integrated in phase 6 ─────────────────────
INSERT INTO tool_definitions (name, slug, opencode_name, category, tier, binary_or_mcp, invocation, default_enabled, risk_tier, note) VALUES
('theHarvester','theharvester','hackbot_tool_theharvester','recon',3,'local_binary','{}',false,'needs_approval','Tier 3 — registered only; not integrated in phase 6. Enable after review.'),
('sherlock','sherlock','hackbot_tool_sherlock','recon',3,'local_binary','{}',false,'needs_approval','Tier 3 — registered only; not integrated in phase 6. Enable after review.'),
('cloud_enum','cloud_enum','hackbot_tool_cloud_enum','misc',3,'local_binary','{}',false,'needs_approval','Tier 3 — registered only; not integrated in phase 6. Enable after review.'),
('gcpbucketbrute','gcpbucketbrute','hackbot_tool_gcpbucketbrute','misc',3,'local_binary','{}',false,'needs_approval','Tier 3 — registered only; not integrated in phase 6. Enable after review.'),
('spray','spray','hackbot_tool_spray','misc',3,'local_binary','{}',false,'destructive','Tier 3 — registered only; not integrated in phase 6. Enable after review.'),
('github_org_scan','github_org_scan','hackbot_tool_github_org_scan','misc',3,'local_binary','{}',false,'needs_approval','Tier 3 — registered only; not integrated in phase 6. Enable after review.')
ON CONFLICT (slug) DO NOTHING;
