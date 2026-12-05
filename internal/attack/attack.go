// Package attack exposes a static, bundled MITRE ATT&CK enterprise technique
// lookup. No network calls at runtime.
package attack

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
)

//go:embed techniques.json
var raw []byte

// Technique is one ATT&CK enterprise technique (sub-techniques included).
type Technique struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Tactics []string `json:"tactics"`
	Stage   string   `json:"stage"`
}

var (
	once  sync.Once
	items []Technique
	byID  map[string]Technique
)

func load() {
	once.Do(func() {
		_ = json.Unmarshal(raw, &items)
		byID = make(map[string]Technique, len(items))
		for i := range items {
			items[i].Stage = stageFor(items[i].Tactics)
			byID[items[i].ID] = items[i]
		}
	})
}

// All returns the bundled technique list.
func All() []Technique {
	load()
	out := make([]Technique, len(items))
	copy(out, items)
	return out
}

// Lookup finds a technique by exact ID (case-insensitive).
func Lookup(id string) (Technique, bool) {
	load()
	t, ok := byID[strings.ToUpper(strings.TrimSpace(id))]
	return t, ok
}

// Stage returns the campaign kill-chain stage for a technique ID.
func Stage(id string) string {
	load()
	if t, ok := byID[strings.ToUpper(strings.TrimSpace(id))]; ok {
		return t.Stage
	}
	return "objective"
}

// Stages is the fixed campaign timeline order.
var Stages = []string{"recon", "initial_access", "execution", "persistence", "privilege_escalation", "lateral_movement", "objective"}

func stageFor(tactics []string) string {
	// Prefer the most specific campaign phase. A technique can have several
	// tactics; this is a display mapping, not an ATT&CK assertion.
	rank := map[string]string{
		"reconnaissance": "recon", "resource-development": "recon",
		"initial-access":       "initial_access",
		"execution":            "execution",
		"persistence":          "persistence",
		"privilege-escalation": "privilege_escalation", "credential-access": "privilege_escalation",
		"defense-evasion": "privilege_escalation", "discovery": "lateral_movement",
		"lateral-movement": "lateral_movement",
		"collection":       "objective", "command-and-control": "objective",
		"exfiltration": "objective", "impact": "objective",
	}
	for _, t := range tactics {
		if s, ok := rank[strings.ToLower(t)]; ok {
			return s
		}
	}
	return "objective"
}
