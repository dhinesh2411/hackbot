package skills

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/dhinesh2411/hackbot/internal/store"
)

const maxFile = 256 * 1024
const maxFiles = 50

type Frontmatter struct {
	Name, Description, Category, License, Version string
	Tags                                          []string
}
type Result struct {
	Imported, Updated, Skipped int
	Errors                     []string
}

func roots() []string {
	v := strings.TrimSpace(os.Getenv("HACKBOT_SKILLS_DIRS"))
	if v == "" {
		home, _ := os.UserHomeDir()
		v = filepath.Join(home, ".agents", "skills") + "," + filepath.Join(home, ".config", "opencode", "skills")
	}
	out := []string{}
	for _, r := range strings.Split(v, ",") {
		r = strings.TrimSpace(r)
		if r != "" {
			if abs, e := filepath.Abs(r); e == nil {
				out = append(out, filepath.Clean(abs))
			}
		}
	}
	return out
}

func parseFrontmatter(md string) (Frontmatter, string, error) {
	var f Frontmatter
	if !strings.HasPrefix(md, "---") {
		return f, md, nil
	}
	rest := strings.TrimPrefix(md, "---")
	i := strings.Index(rest, "\n---")
	if i < 0 {
		return f, md, nil
	}
	fm := rest[:i]
	content := strings.TrimPrefix(rest[i+4:], "\n")
	var raw struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
		Category    string `yaml:"category"`
		License     string `yaml:"license"`
		Version     string `yaml:"version"`
		Tags        any    `yaml:"tags"`
	}
	var fallbackTags []string
	if err := yaml.Unmarshal([]byte(fm), &raw); err != nil {
		// Tolerate generated frontmatter such as "description: > text" (invalid YAML).
		for _, line := range strings.Split(fm, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.SplitN(line, ":", 2)
			if len(parts) != 2 {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(parts[0]))
			v := strings.TrimSpace(parts[1])
			v = strings.TrimSpace(strings.TrimPrefix(v, ">"))
			switch k {
			case "name":
				raw.Name = v
			case "description":
				raw.Description = v
			case "category":
				raw.Category = v
			case "license":
				raw.License = v
			case "version":
				raw.Version = v
			case "tags":
				for _, t := range strings.Split(strings.Trim(v, "[]"), ",") {
					t = strings.Trim(strings.TrimSpace(t), "\"'")
					if t != "" {
						fallbackTags = append(fallbackTags, t)
					}
				}
			}
		}
	}
	f.Name = raw.Name
	f.Description = raw.Description
	f.Category = raw.Category
	f.License = raw.License
	f.Version = raw.Version
	switch t := raw.Tags.(type) {
	case []any:
		for _, x := range t {
			f.Tags = append(f.Tags, fmt.Sprint(x))
		}
	case string:
		f.Tags = []string{t}
	}
	f.Tags = append(f.Tags, fallbackTags...)
	return f, content, nil
}
func inside(root, path string) bool {
	r := root + string(os.PathSeparator)
	return path == root || strings.HasPrefix(path, r)
}
func insideAny(roots []string, path string) bool {
	for _, r := range roots {
		if inside(r, path) {
			return true
		}
	}
	return false
}

// collectSkillFiles follows directory symlinks inside the allowlisted roots so
// that ~/.config/opencode/skills -> ~/.agents/skills imports the real skills.
func collectSkillFiles(root string, allowed []string) ([]string, error) {
	files := []string{}
	seen := map[string]bool{}
	var walk func(string) error
	walk = func(dir string) error {
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return err
		}
		if seen[real] {
			return nil
		}
		seen[real] = true
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			info, err := os.Stat(p)
			if err != nil {
				continue
			}
			if info.IsDir() {
				target, err := filepath.EvalSymlinks(p)
				if err != nil || !insideAny(allowed, target) {
					continue
				}
				if err := walk(p); err != nil {
					return err
				}
				continue
			}
			if e.Name() == "SKILL.md" {
				files = append(files, p)
			}
		}
		return nil
	}
	if err := walk(root); err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

func Import(ctx context.Context, st *store.Store, dir string, dry bool, include, exclude []string) (Result, error) {
	var res Result
	allowed := roots()
	if len(allowed) == 0 {
		return res, errors.New("HACKBOT_SKILLS_DIRS is empty")
	}
	if dir == "" {
		dir = allowed[0]
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return res, err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return res, err
	}
	okRoot := false
	for _, r := range allowed {
		rr, _ := filepath.EvalSymlinks(r)
		if rr != "" && inside(rr, real) {
			okRoot = true
			break
		}
	}
	if !okRoot {
		return res, fmt.Errorf("skill dir %s is outside HACKBOT_SKILLS_DIRS", dir)
	}
	allowedReal := make([]string, 0, len(allowed))
	for _, r := range allowed {
		if rr, e := filepath.EvalSymlinks(r); e == nil && rr != "" {
			allowedReal = append(allowedReal, rr)
		}
	}
	files, err := collectSkillFiles(real, allowedReal)
	if err != nil {
		return res, err
	}
	sort.Strings(files)
	for _, mdPath := range files {
		rel, _ := filepath.Rel(real, mdPath)
		first := strings.Split(filepath.ToSlash(rel), "/")[0]
		name := strings.TrimSuffix(filepath.Base(filepath.Dir(mdPath)), "/")
		matched := len(include) == 0
		for _, pat := range include {
			if ok, _ := filepath.Match(pat, first); ok {
				matched = true
			}
		}
		for _, pat := range exclude {
			if ok, _ := filepath.Match(pat, first); ok {
				matched = false
			}
		}
		if !matched {
			res.Skipped++
			continue
		}
		raw, e := os.ReadFile(mdPath)
		if e != nil {
			res.Errors = append(res.Errors, rel+": "+e.Error())
			continue
		}
		clean := strings.ReplaceAll(string(raw), "\x00", "")
		if !utf8.ValidString(clean) {
			res.Errors = append(res.Errors, rel+": invalid UTF-8")
			continue
		}
		fm, content, e := parseFrontmatter(clean)
		if e != nil {
			res.Errors = append(res.Errors, rel+": "+e.Error())
			continue
		}
		if fm.Name != "" {
			name = fm.Name
		}
		chars := len([]rune(content))
		if chars > maxFile {
			res.Errors = append(res.Errors, rel+": content exceeds 256 KB")
			continue
		}
		h := sha256.Sum256([]byte(content))
		dirPath := filepath.Dir(mdPath)
		filesJSON := []map[string]string{}
		n := 0
		entries, _ := os.ReadDir(dirPath)
		for _, en := range entries {
			if n >= maxFiles {
				break
			}
			if en.IsDir() || en.Name() == "SKILL.md" {
				continue
			}
			p := filepath.Join(dirPath, en.Name())
			b, e := os.ReadFile(p)
			if e != nil || len(b) > maxFile {
				continue
			}
			if strings.ContainsRune(string(b), 0) {
				continue
			}
			filesJSON = append(filesJSON, map[string]string{"name": en.Name(), "content": string(b)})
			n++
		}
		fb, _ := json.Marshal(filesJSON)
		if dry {
			res.Imported++
			continue
		}
		_, e = st.UpsertImportedSkill(ctx, store.SkillImportParams{Name: name, Description: fm.Description, Content: content, Category: fm.Category, License: fm.License, Version: fm.Version, Tags: fm.Tags, Files: fb, ContentChars: chars, ContentSHA: hex.EncodeToString(h[:]), Enabled: true, SourcePath: mdPath, Pack: first})
		if e != nil {
			res.Errors = append(res.Errors, rel+": "+e.Error())
			continue
		}
		res.Imported++
	}
	return res, nil
}
