package hive

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// ManifestFileName is the repository index file stored at the repo root.
	ManifestFileName = "skills.manifest.json"

	// DefaultRemoteName is the git remote name used for origin setup and sync.
	DefaultRemoteName = "origin"

	// DefaultRemoteURL is the default remote repository URL.
	DefaultRemoteURL = "git@github.com:eomecon/skill-hive.git"

	// DefaultBranch is the default git branch for the repository.
	DefaultBranch = "main"

	// KindExternal identifies skills imported from upstream repositories.
	KindExternal = "external"

	// KindCustom identifies skills authored locally in this repository.
	KindCustom = "custom"
)

var (
	// ErrInvalidConfig indicates an invalid repository or CLI configuration.
	ErrInvalidConfig = errors.New("invalid config")

	// ErrInvalidManifest indicates malformed or invalid manifest data.
	ErrInvalidManifest = errors.New("invalid manifest")

	// ErrSkillNotFound indicates a requested skill is not registered or present.
	ErrSkillNotFound = errors.New("skill not found")

	// ErrSkillExists indicates a skill with the same name already exists.
	ErrSkillExists = errors.New("skill already exists")

	// ErrInvalidSkill indicates a skill directory lacks a valid SKILL.md frontmatter.
	ErrInvalidSkill = errors.New("invalid skill")

	// ErrCommandFailed indicates an external tool invocation failed.
	ErrCommandFailed = errors.New("command failed")
)

// Manifest represents the top-level skills.manifest.json structure.
type Manifest struct {
	SchemaVersion int     `json:"schemaVersion"`
	Skills        []Skill `json:"skills"`
}

// Skill describes one managed skill entry in the manifest.
type Skill struct {
	Name    string  `json:"name"`
	Kind    string  `json:"kind"`
	Path    string  `json:"path"`
	Group   string  `json:"group,omitempty"`
	Version string  `json:"version,omitempty"`
	Source  *Source `json:"source,omitempty"`
	License string  `json:"license,omitempty"`
	Note    string  `json:"note,omitempty"`
}

// Source captures upstream provenance for an external skill.
type Source struct {
	GuideURL   string `json:"guideUrl,omitempty"`
	RepoURL    string `json:"repoUrl"`
	RepoPath   string `json:"repoPath"`
	Branch     string `json:"branch"`
	Commit     string `json:"commit,omitempty"`
	ImportedAt string `json:"importedAt,omitempty"`
}

// Frontmatter holds parsed metadata from a SKILL.md header.
type Frontmatter struct {
	Name        string
	Description string
	Version     string
	License     string
}

// Config configures a Hive repository manager.
type Config struct {
	RepoRoot string
	Runner   Runner
	Now      func() time.Time
}

// Validate checks configuration invariants and applies defaults.
func (c *Config) Validate() error {
	if strings.TrimSpace(c.RepoRoot) == "" {
		return fmt.Errorf("%w: repo root is required", ErrInvalidConfig)
	}
	absRoot, err := filepath.Abs(c.RepoRoot)
	if err != nil {
		return fmt.Errorf("%w: resolve repo root: %w", ErrInvalidConfig, err)
	}
	c.RepoRoot = absRoot
	if c.Runner == nil {
		c.Runner = ExecRunner{}
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	return nil
}

// Hive manages skills, manifests, symlinks, and git remote synchronization.
type Hive struct {
	cfg Config
}

// New validates cfg and returns a configured Hive manager.
func New(cfg Config) (*Hive, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &Hive{cfg: cfg}, nil
}

// RepoRoot returns the resolved repository root path.
func (h *Hive) RepoRoot() string {
	return h.cfg.RepoRoot
}

// ManifestPath returns the path to skills.manifest.json.
func (h *Hive) ManifestPath() string {
	return filepath.Join(h.cfg.RepoRoot, ManifestFileName)
}

// LoadManifest reads and validates skills.manifest.json from the repository root.
func (h *Hive) LoadManifest() (Manifest, error) {
	data, err := os.ReadFile(h.ManifestPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Manifest{SchemaVersion: 1, Skills: []Skill{}}, nil
		}
		return Manifest{}, fmt.Errorf("read manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("%w: decode json: %w", ErrInvalidManifest, err)
	}
	if m.SchemaVersion == 0 {
		m.SchemaVersion = 1
	}
	if m.Skills == nil {
		m.Skills = []Skill{}
	}
	return m, nil
}

// SaveManifest sorts skills deterministically and writes skills.manifest.json.
func (h *Hive) SaveManifest(m Manifest) error {
	if m.SchemaVersion == 0 {
		m.SchemaVersion = 1
	}
	sort.Slice(m.Skills, func(i, j int) bool {
		if m.Skills[i].Kind != m.Skills[j].Kind {
			return m.Skills[i].Kind < m.Skills[j].Kind
		}
		return m.Skills[i].Name < m.Skills[j].Name
	})

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return fmt.Errorf("%w: encode json: %w", ErrInvalidManifest, err)
	}

	tmpPath := h.ManifestPath() + ".tmp"
	if err := os.WriteFile(tmpPath, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write temp manifest: %w", err)
	}
	if err := os.Rename(tmpPath, h.ManifestPath()); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename manifest: %w", err)
	}
	return nil
}

// ParseFrontmatter extracts YAML frontmatter fields from SKILL.md content.
func ParseFrontmatter(content []byte) (Frontmatter, error) {
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return Frontmatter{}, fmt.Errorf("%w: missing YAML frontmatter opening ---", ErrInvalidSkill)
	}

	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end == -1 {
		return Frontmatter{}, fmt.Errorf("%w: missing YAML frontmatter closing ---", ErrInvalidSkill)
	}

	var fm Frontmatter
	var currentKey string
	var descLines []string
	var blockScalar bool

	flushDesc := func() {
		if len(descLines) > 0 {
			fm.Description = strings.TrimSpace(strings.Join(descLines, " "))
			descLines = nil
		}
		blockScalar = false
	}

	for i := 1; i < end; i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			if currentKey == "description" && (blockScalar || trimmed != "") {
				descLines = append(descLines, trimmed)
			}
			continue
		}

		flushDesc()
		currentKey = ""

		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		currentKey = key

		switch key {
		case "name":
			fm.Name = trimQuotes(val)
		case "version":
			if fm.Version == "" {
				fm.Version = trimQuotes(val)
			}
		case "license":
			if fm.License == "" {
				fm.License = trimQuotes(val)
			}
		case "description":
			if val == ">" || val == ">-" || val == "|" || val == "|-" {
				blockScalar = true
				continue
			}
			fm.Description = trimQuotes(val)
		}
	}
	flushDesc()

	if fm.Version == "" {
		fm.Version = extractMetadataField(lines[1:end], "version")
	}

	if fm.Name == "" {
		return Frontmatter{}, fmt.Errorf("%w: missing frontmatter name", ErrInvalidSkill)
	}
	if !isValidSkillName(fm.Name) {
		return Frontmatter{}, fmt.Errorf("%w: invalid skill name %q", ErrInvalidSkill, fm.Name)
	}
	return fm, nil
}

func trimQuotes(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

func extractMetadataField(lines []string, field string) string {
	inMeta := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			inMeta = strings.TrimSpace(strings.SplitN(line, ":", 2)[0]) == "metadata"
			continue
		}
		if !inMeta {
			continue
		}
		if strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   ") {
			k, v, ok := strings.Cut(trimmed, ":")
			if ok && strings.TrimSpace(k) == field {
				return trimQuotes(strings.TrimSpace(v))
			}
		}
	}
	return ""
}

func isValidSkillName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		ch := name[i]
		isLower := ch >= 'a' && ch <= 'z'
		isDigit := ch >= '0' && ch <= '9'
		if i == 0 && !isLower && !isDigit {
			return false
		}
		if !isLower && !isDigit && ch != '-' {
			return false
		}
	}
	return true
}
