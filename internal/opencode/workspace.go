package opencode

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

// Workspace is an isolated per-session opencode config + project directory.
//
// We isolate XDG_CONFIG_HOME (so the user's global agents/MCPs are not loaded)
// while keeping the real HOME so opencode's own provider auth remains available
// for native profiles. Custom provider keys are written into the 0600 config
// and the whole tree is removed after the session.
type Workspace struct {
	Root       string
	ConfigDir  string
	ConfigPath string
	PluginPath string
	OutputDir  string
	TmpDir     string
}

// PrepareWorkspace creates the directory tree, writes opencode.json and the
// gating plugin.
func PrepareWorkspace(base string, taskID, sessionID uuid.UUID, config, plugin []byte) (*Workspace, error) {
	root := filepath.Join(base, taskID.String(), sessionID.String())
	w := &Workspace{
		Root:       root,
		ConfigDir:  filepath.Join(root, "config"),
		ConfigPath: filepath.Join(root, "config", "opencode", "opencode.json"),
		PluginPath: filepath.Join(root, ".opencode", "plugins", "hackbot", "index.js"),
		OutputDir:  filepath.Join(root, "output"),
		TmpDir:     filepath.Join(root, "tmp"),
	}
	for _, dir := range []string{
		filepath.Dir(w.ConfigPath),
		filepath.Dir(w.PluginPath),
		w.OutputDir,
		w.TmpDir,
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(w.ConfigPath, config, 0o600); err != nil {
		return nil, fmt.Errorf("write opencode config: %w", err)
	}
	if len(plugin) > 0 {
		if err := os.WriteFile(w.PluginPath, plugin, 0o600); err != nil {
			return nil, fmt.Errorf("write plugin: %w", err)
		}
		helperPath := filepath.Join(filepath.Dir(w.PluginPath), "session_helpers.mjs")
		if err := os.WriteFile(helperPath, PluginHelpersSource(), 0o600); err != nil {
			return nil, fmt.Errorf("write plugin helpers: %w", err)
		}
	}
	return w, nil
}

// Cleanup removes the workspace (the config may contain provider keys).
func (w *Workspace) Cleanup() error {
	if w == nil || w.Root == "" {
		return nil
	}
	return os.RemoveAll(w.Root)
}

// SkillFile is one selected skill written into the session workspace.
type SkillFile struct {
	Name        string
	Description string
	Content     string
	Files       []SkillFile
}

// WriteSkills materializes selected skills under .opencode/skills so opencode's
// own skill loader sees them. The manager also appends the instructions to the
// agent system prompt for deterministic model context.
func (w *Workspace) WriteSkills(skills []SkillFile) error {
	for _, sk := range skills {
		slug := slugify(sk.Name)
		if slug == "" {
			slug = "skill"
		}
		root := filepath.Join(w.Root, ".opencode", "skills", slug)
		if err := os.MkdirAll(root, 0o700); err != nil {
			return err
		}
		front := fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n", sk.Name, sk.Description)
		if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(front+sk.Content), 0o600); err != nil {
			return err
		}
		for _, f := range sk.Files {
			name := filepath.Base(f.Name)
			if name == "" || name == "." || name == ".." {
				continue
			}
			if err := os.WriteFile(filepath.Join(root, name), []byte(f.Content), 0o600); err != nil {
				return err
			}
		}
	}
	return nil
}
