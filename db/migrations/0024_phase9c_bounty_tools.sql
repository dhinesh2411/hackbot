-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0024 — additional bug-bounty registry tools
--
-- Binaries are expected in the host Go bin (mounted at /opt/hackbot-tools) or
-- installed with scripts/install-go-tools.sh. All are opt-in per engagement.
-- ═══════════════════════════════════════════════════════════════════════════════

INSERT INTO tool_definitions
    (name, slug, opencode_name, category, tier, binary_or_mcp, invocation, default_enabled, risk_tier, note)
VALUES
('naabu','naabu','hackbot_tool_naabu','recon',2,'local_binary',
 '{"command":"naabu","args":["-host","{{target}}","-silent","-p","80,443,8000,8080,8443"]}',
 false,'needs_approval','Port discovery; pass a host/IP target, not a URL.'),
('tlsx','tlsx','hackbot_tool_tlsx','tls',2,'local_binary',
 '{"command":"tlsx","args":["-u","{{target}}","-silent"]}',
 false,'safe','TLS certificate/SAN/version collection.'),
('subzy','subzy','hackbot_tool_subzy','recon',2,'local_binary',
 '{"command":"subzy","args":["run","--target","{{target}}","--hide_fails"]}',
 false,'needs_approval','Subdomain takeover fingerprints; pass a domain.'),
('crlfuzz','crlfuzz','hackbot_tool_crlfuzz','injection',2,'local_binary',
 '{"command":"crlfuzz","args":["-u","{{target}}","-s"]}',
 false,'needs_approval','CRLF injection probe; pass a URL.'),
('urlfinder','urlfinder','hackbot_tool_urlfinder','web_probe',2,'local_binary',
 '{"command":"urlfinder","args":["-d","{{target}}","-silent"]}',
 false,'safe','Archive/URL discovery; pass a domain.'),
('shortscan','shortscan','hackbot_tool_shortscan','web_probe',2,'local_binary',
 '{"command":"shortscan","args":["{{target}}"]}',
 false,'needs_approval','IIS 8.3 short-filename enumeration; pass a URL.'),
('cdncheck','cdncheck','hackbot_tool_cdncheck','recon',2,'local_binary',
 '{"command":"cdncheck","args":["-i","{{target}}"]}',
 false,'safe','CDN/WAF/cloud detection; pass an IP or domain.'),
('grpcurl','grpcurl','hackbot_tool_grpcurl','misc',2,'local_binary',
 '{"command":"grpcurl","args":["-plaintext","{{target}}","list"]}',
 false,'needs_approval','gRPC reflection enumeration; pass host:port.')
ON CONFLICT (slug) DO NOTHING;
