package opencode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestPrepareWorkspaceWritesSessionHelpers(t *testing.T) {
	ws, err := PrepareWorkspace(t.TempDir(), uuid.New(), uuid.New(), []byte("{}"), PluginSource())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(ws.PluginPath), "session_helpers.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "isSessionExpired") || !strings.Contains(string(b), "mergeSetCookie") {
		t.Fatalf("helper source incomplete: %s", string(b))
	}
}
