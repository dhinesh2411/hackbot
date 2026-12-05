package orchestrator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/scope"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type intentDoc struct {
	Goal      string   `json:"goal"`
	Rationale string   `json:"rationale"`
	AssetIDs  []string `json:"asset_ids"`
}

type intentsPayload struct {
	Intents []intentDoc `json:"intents"`
}

type factDoc struct {
	Claim      string   `json:"claim"`
	AssetIDs   []string `json:"asset_ids"`
	EvidenceID string   `json:"evidence_id"`
}

type hintDoc struct {
	Text     string   `json:"text"`
	AssetIDs []string `json:"asset_ids"`
}

type newAssetDoc struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

type workerReportPayload struct {
	Facts     []factDoc     `json:"facts"`
	Hints     []hintDoc     `json:"hints"`
	NewAssets []newAssetDoc `json:"new_assets"`
}

type graphState struct {
	GoalNodeID    uuid.UUID
	GoalNodeFound bool
	Assets        []model.Asset
	AssetByID     map[string]model.Asset
	Facts         []factView
	Intents       []intentView
	IntentHashes  map[string]bool
}

func loadGraphState(ctx context.Context, st *store.Store, task *model.Task) (*graphState, error) {
	assets, err := st.ListAllAssets(ctx, task.EngagementID)
	if err != nil {
		return nil, err
	}
	g, err := st.GetGraph(ctx, task.ID)
	if err != nil {
		return nil, err
	}
	gs := &graphState{
		Assets: assets, AssetByID: map[string]model.Asset{},
		IntentHashes: map[string]bool{},
	}
	for _, a := range assets {
		gs.AssetByID[a.ID.String()] = a
	}
	for _, n := range g.Nodes {
		switch n.Type {
		case "goal":
			if !gs.GoalNodeFound {
				gs.GoalNodeID = n.ID
				gs.GoalNodeFound = true
			}
		case "intent":
			var c struct {
				Goal     string   `json:"goal"`
				AssetIDs []string `json:"asset_ids"`
			}
			_ = json.Unmarshal(n.Content, &c)
			gs.Intents = append(gs.Intents, intentView{Goal: c.Goal, AssetIDs: c.AssetIDs})
			gs.IntentHashes[intentHash(c.Goal, c.AssetIDs)] = true
		case "fact", "hint":
			text := strings.TrimSpace(string(n.Content))
			var c struct {
				Claim string `json:"claim"`
				Text  string `json:"text"`
			}
			if json.Unmarshal(n.Content, &c) == nil {
				if c.Claim != "" {
					text = c.Claim
				} else if c.Text != "" {
					text = c.Text
				}
			}
			gs.Facts = append(gs.Facts, factView{Kind: n.Type, Text: text})
		}
	}
	return gs, nil
}

func ensureGoalNode(ctx context.Context, st *store.Store, task *model.Task, gs *graphState) error {
	if gs.GoalNodeFound {
		return nil
	}
	content, _ := json.Marshal(map[string]any{"goal": task.Goal})
	n, err := st.CreateNode(ctx, task.ID, "goal", content)
	if err != nil {
		return err
	}
	gs.GoalNodeID = n.ID
	gs.GoalNodeFound = true
	return nil
}

func intentHash(goal string, assetIDs []string) string {
	ids := append([]string{}, assetIDs...)
	sort.Strings(ids)
	h := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(goal)) + "|" + strings.Join(ids, ",")))
	return hex.EncodeToString(h[:])
}

func createIntentNode(ctx context.Context, st *store.Store, task *model.Task, gs *graphState, in intentDoc, round int) (uuid.UUID, error) {
	in.Goal = strings.TrimSpace(in.Goal)
	if in.Goal == "" {
		return uuid.Nil, fmt.Errorf("empty intent goal")
	}
	validIDs := filterAssetIDs(in.AssetIDs, gs.AssetByID)
	content, _ := json.Marshal(map[string]any{
		"goal": in.Goal, "rationale": in.Rationale, "asset_ids": validIDs, "round": round,
	})
	n, err := st.CreateNode(ctx, task.ID, "intent", content)
	if err != nil {
		return uuid.Nil, err
	}
	if err := st.CreateEdge(ctx, task.ID, gs.GoalNodeID, n.ID, "spawns"); err != nil {
		return uuid.Nil, err
	}
	for _, id := range validIDs {
		if aid, err := uuid.Parse(id); err == nil {
			_ = st.CreateAnchor(ctx, task.ID, n.ID, aid)
		}
	}
	return n.ID, nil
}

func writeWorkerReport(ctx context.Context, st *store.Store, task *model.Task, gs *graphState, intentNodeID uuid.UUID, sessionID uuid.UUID, rep workerReportPayload) (facts, hints, assets int, err error) {
	anchor := func(nodeID uuid.UUID, ids []string) {
		for _, sid := range filterAssetIDs(ids, gs.AssetByID) {
			if aid, e := uuid.Parse(sid); e == nil {
				_ = st.CreateAnchor(ctx, task.ID, nodeID, aid)
			}
		}
	}
	for _, f := range rep.Facts {
		f.Claim = strings.TrimSpace(f.Claim)
		if f.Claim == "" {
			continue
		}
		content, _ := json.Marshal(map[string]any{
			"claim": f.Claim, "evidence_id": f.EvidenceID, "session_id": sessionID.String(),
		})
		n, e := st.CreateNode(ctx, task.ID, "fact", content)
		if e != nil {
			return facts, hints, assets, e
		}
		_ = st.CreateEdge(ctx, task.ID, intentNodeID, n.ID, "yields")
		anchor(n.ID, f.AssetIDs)
		gs.Facts = append(gs.Facts, factView{Kind: "fact", Text: f.Claim})
		facts++
	}
	for _, h := range rep.Hints {
		h.Text = strings.TrimSpace(h.Text)
		if h.Text == "" {
			continue
		}
		content, _ := json.Marshal(map[string]any{"text": h.Text, "session_id": sessionID.String()})
		n, e := st.CreateNode(ctx, task.ID, "hint", content)
		if e != nil {
			return facts, hints, assets, e
		}
		_ = st.CreateEdge(ctx, task.ID, intentNodeID, n.ID, "yields")
		anchor(n.ID, h.AssetIDs)
		gs.Facts = append(gs.Facts, factView{Kind: "hint", Text: h.Text})
		hints++
	}
	for _, na := range rep.NewAssets {
		value, ok := normalizeNewAsset(na.Type, na.Value)
		if !ok {
			continue
		}
		a, e := st.EnsureAsset(ctx, model.Asset{
			EngagementID: task.EngagementID, Type: na.Type, Value: value, DiscoveredBy: "agent",
		})
		if e != nil {
			continue
		}
		gs.AssetByID[a.ID.String()] = *a
		gs.Assets = append(gs.Assets, *a)
		_ = st.CreateAnchor(ctx, task.ID, intentNodeID, a.ID)
		content, _ := json.Marshal(map[string]any{"claim": "discovered asset " + a.Type + " " + a.Value})
		n, e := st.CreateNode(ctx, task.ID, "fact", content)
		if e == nil {
			_ = st.CreateEdge(ctx, task.ID, intentNodeID, n.ID, "yields")
			_ = st.CreateAnchor(ctx, task.ID, n.ID, a.ID)
		}
		assets++
	}
	return facts, hints, assets, nil
}

func appendHint(ctx context.Context, st *store.Store, task *model.Task, gs *graphState, text string) {
	content, _ := json.Marshal(map[string]any{"text": text, "system": true})
	n, err := st.CreateNode(ctx, task.ID, "hint", content)
	if err != nil {
		return
	}
	_ = st.CreateEdge(ctx, task.ID, gs.GoalNodeID, n.ID, "yields")
	gs.Facts = append(gs.Facts, factView{Kind: "hint", Text: text})
}

func filterAssetIDs(ids []string, byID map[string]model.Asset) []string {
	out := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if _, ok := byID[id]; ok && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func normalizeNewAsset(typ, value string) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 2048 || !model.Contains(model.AssetTypes, typ) {
		return "", false
	}
	switch typ {
	case "domain", "subdomain":
		v, err := scope.NormalizeHost(value)
		return v, err == nil
	case "ip":
		addr, err := netip.ParseAddr(strings.Trim(value, "[]"))
		if err != nil {
			return "", false
		}
		return addr.String(), true
	default:
		return value, true
	}
}

func parseIntents(file []byte, text string) ([]intentDoc, error) {
	raw := file
	if len(strings.TrimSpace(string(raw))) == 0 {
		raw = extractJSONObject(text)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("no intents JSON found")
	}
	var p intentsPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	return p.Intents, nil
}

func parseWorkerReport(file []byte, text string) (workerReportPayload, error) {
	raw := file
	if len(strings.TrimSpace(string(raw))) == 0 {
		raw = extractJSONObject(text)
	}
	var p workerReportPayload
	if len(raw) == 0 {
		return p, fmt.Errorf("no worker report JSON found")
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, err
	}
	return p, nil
}

// extractJSONObject returns the largest {...} span in s (tolerates prose around
// the structured output from models that ignore the "tool only" instruction).
func extractJSONObject(s string) []byte {
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start < 0 || end <= start {
		return nil
	}
	return []byte(s[start : end+1])
}
