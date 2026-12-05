-- ═══════════════════════════════════════════════════════════════════════════════
-- Hackbot 0003 — coverage view
--
-- "Tested" is derived from the exploration graph, not from tool-call volume:
-- an asset counts as tested once a fact/finding node is anchored to it. This
-- keeps coverage auditable (every tested asset has graph evidence).
-- ═══════════════════════════════════════════════════════════════════════════════

CREATE VIEW asset_coverage AS
SELECT
    a.id            AS asset_id,
    a.engagement_id,
    EXISTS (
        SELECT 1
        FROM anchors an
        JOIN exploration_nodes n ON n.id = an.node_id
        WHERE an.asset_id = a.id AND n.type IN ('fact','finding')
    ) AS tested,
    (
        SELECT count(*)
        FROM anchors an
        JOIN exploration_nodes n ON n.id = an.node_id
        JOIN findings f ON f.node_id = n.id
        WHERE an.asset_id = a.id
    ) AS findings_count,
    (
        SELECT max(n.created_at)
        FROM anchors an
        JOIN exploration_nodes n ON n.id = an.node_id
        WHERE an.asset_id = a.id
    ) AS last_activity_at
FROM assets a;
