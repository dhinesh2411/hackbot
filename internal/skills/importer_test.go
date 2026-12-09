package skills

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestImportFollowsSymlinkedSkillDirs(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "agents")
	skill := filepath.Join(target, "linked-skill")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: linked-skill\ndescription: linked\ntags: [linked]\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(root, "config")
	if err := os.MkdirAll(config, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(skill, filepath.Join(config, "linked-skill")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HACKBOT_SKILLS_DIRS", config+","+target)
	res, err := Import(context.Background(), nil, config, true, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Imported != 1 {
		t.Fatalf("imported=%d errors=%v", res.Imported, res.Errors)
	}
}
