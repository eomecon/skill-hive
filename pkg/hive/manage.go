package hive

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SkillReport describes a skill's manifest entry and local validation status.
type SkillReport struct {
	Skill       Skill
	OnDisk      bool
	Optional    bool
	Frontmatter Frontmatter
	Warnings    []string
}

// DoctorConfig configures repository health checks.
type DoctorConfig struct {
	VerifyDisk bool
}

// DoctorReport summarizes repository health checks.
type DoctorReport struct {
	Skills          []SkillReport
	UnindexedPaths  []string
	ManifestPresent bool
	HasErrors       bool
}

// List returns skills from the manifest, optionally filtered by kind ("external" or "custom") and group.
func (h *Hive) List(kind string, group ...string) ([]Skill, error) {
	if kind != "" && kind != KindExternal && kind != KindCustom {
		return nil, fmt.Errorf("%w: unknown kind %q", ErrInvalidConfig, kind)
	}
	groupFilter := ""
	if len(group) > 0 {
		groupFilter = strings.TrimSpace(group[0])
	}
	m, err := h.LoadManifest()
	if err != nil {
		return nil, err
	}
	if kind == "" && groupFilter == "" {
		return m.Skills, nil
	}
	filtered := make([]Skill, 0, len(m.Skills))
	for _, s := range m.Skills {
		if kind != "" && s.Kind != kind {
			continue
		}
		if groupFilter != "" && s.Group != groupFilter {
			continue
		}
		filtered = append(filtered, s)
	}
	return filtered, nil
}

// NewCustomConfig configures scaffolding a new local custom skill.
type NewCustomConfig struct {
	Name        string
	Description string
	Version     string
	License     string
	Group       string
}

// CreateCustom scaffolds custom/<name>/SKILL.md and registers it in skills.manifest.json.
func (h *Hive) CreateCustom(cfg NewCustomConfig) (Skill, error) {
	name := strings.TrimSpace(cfg.Name)
	if !isValidSkillName(name) {
		return Skill{}, fmt.Errorf("%w: invalid skill name %q (must match ^[a-z0-9][a-z0-9-]*$)", ErrInvalidSkill, name)
	}

	m, err := h.LoadManifest()
	if err != nil {
		return Skill{}, err
	}
	for _, existing := range m.Skills {
		if existing.Name == name {
			return Skill{}, fmt.Errorf("%w: %s", ErrSkillExists, name)
		}
	}

	relPath := filepath.ToSlash(filepath.Join(KindCustom, name))
	absDir := filepath.Join(h.cfg.RepoRoot, filepath.FromSlash(relPath))
	if _, err := os.Stat(absDir); err == nil {
		return Skill{}, fmt.Errorf("%w: directory %s already exists", ErrSkillExists, relPath)
	}

	desc := strings.TrimSpace(cfg.Description)
	if desc == "" {
		desc = fmt.Sprintf("Custom skill %s. Describe when and how agents should load and apply it.", name)
	}
	version := strings.TrimSpace(cfg.Version)
	if version == "" {
		version = "0.1.0"
	}

	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return Skill{}, fmt.Errorf("create skill directory: %w", err)
	}

	skillMD := fmt.Sprintf("---\nname: %s\ndescription: %q\n---\n\n# %s\n\n## When to use\n\n- Describe the trigger conditions and scope.\n\n## Instructions\n\n1. Step-by-step instructions.\n", name, desc, name)
	if err := os.WriteFile(filepath.Join(absDir, "SKILL.md"), []byte(skillMD), 0o644); err != nil {
		return Skill{}, fmt.Errorf("write SKILL.md: %w", err)
	}

	skill := Skill{
		Name:    name,
		Kind:    KindCustom,
		Path:    relPath,
		Group:   strings.TrimSpace(cfg.Group),
		Version: version,
		License: strings.TrimSpace(cfg.License),
	}
	m.Skills = append(m.Skills, skill)
	if err := h.SaveManifest(m); err != nil {
		return Skill{}, err
	}
	return skill, nil
}

// Doctor validates manifest entries, SKILL.md frontmatter, and unindexed directories on disk.
// By default, missing external cache directories (under external/) are treated as uninstalled optional entries.
func (h *Hive) Doctor(opts ...DoctorConfig) (DoctorReport, error) {
	var cfg DoctorConfig
	if len(opts) > 0 {
		cfg = opts[0]
	}
	report := DoctorReport{}
	if _, err := os.Stat(h.ManifestPath()); err == nil {
		report.ManifestPresent = true
	}

	m, err := h.LoadManifest()
	if err != nil {
		return report, err
	}

	indexedPaths := make(map[string]struct{}, len(m.Skills))
	seenNames := make(map[string]struct{}, len(m.Skills))

	for _, s := range m.Skills {
		sr := SkillReport{Skill: s}
		if _, dup := seenNames[s.Name]; dup {
			sr.Warnings = append(sr.Warnings, "duplicate skill name in manifest")
			report.HasErrors = true
		}
		seenNames[s.Name] = struct{}{}

		cleanRel := filepath.ToSlash(filepath.Clean(s.Path))
		indexedPaths[cleanRel] = struct{}{}

		if s.Kind == KindExternal && (s.Source == nil || s.Source.RepoURL == "" || s.Source.RepoPath == "") {
			sr.Warnings = append(sr.Warnings, "external skill missing source.repoUrl or source.repoPath")
			report.HasErrors = true
		}

		absDir := filepath.Join(h.cfg.RepoRoot, filepath.FromSlash(cleanRel))
		skillMDPath := filepath.Join(absDir, "SKILL.md")
		data, err := os.ReadFile(skillMDPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				if s.Kind == KindExternal && !cfg.VerifyDisk {
					sr.Optional = true
					sr.Warnings = append(sr.Warnings, "not installed (external cache)")
					report.Skills = append(report.Skills, sr)
					continue
				}
				sr.Warnings = append(sr.Warnings, "missing SKILL.md on disk")
			} else {
				sr.Warnings = append(sr.Warnings, fmt.Sprintf("read SKILL.md: %v", err))
			}
			report.HasErrors = true
			report.Skills = append(report.Skills, sr)
			continue
		}
		sr.OnDisk = true

		fm, err := ParseFrontmatter(data)
		if err != nil {
			sr.Warnings = append(sr.Warnings, err.Error())
			report.HasErrors = true
		} else {
			sr.Frontmatter = fm
			if fm.Name != s.Name {
				sr.Warnings = append(sr.Warnings, fmt.Sprintf("frontmatter name %q differs from manifest name %q", fm.Name, s.Name))
				report.HasErrors = true
			}
			if fm.Description == "" {
				sr.Warnings = append(sr.Warnings, "frontmatter description is empty")
			}
		}

		report.Skills = append(report.Skills, sr)
	}

	for _, kind := range []string{KindExternal, KindCustom} {
		dir := filepath.Join(h.cfg.RepoRoot, kind)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			rel := kind + "/" + ent.Name()
			if _, ok := indexedPaths[rel]; !ok {
				if _, err := os.Stat(filepath.Join(dir, ent.Name(), "SKILL.md")); err == nil {
					report.UnindexedPaths = append(report.UnindexedPaths, rel)
					report.HasErrors = true
				}
			}
		}
	}

	return report, nil
}

// IsInstalled reports whether the skill directory contains a SKILL.md on disk.
func (h *Hive) IsInstalled(s Skill) bool {
	cleanRel := filepath.ToSlash(filepath.Clean(s.Path))
	absDir := filepath.Join(h.cfg.RepoRoot, filepath.FromSlash(cleanRel))
	_, err := os.Stat(filepath.Join(absDir, "SKILL.md"))
	return err == nil
}

// LinkConfig configures symlinking skills from skill-hive into agent skill directories.
type LinkConfig struct {
	Targets   []string
	Names     []string
	Force     bool
	Uninstall bool
}

// LinkAction records the outcome for one skill link operation.
type LinkAction struct {
	Skill  string
	Target string
	Action string
}

// Link creates or removes symlinks from managed skills into target agent directories.
func (h *Hive) Link(cfg LinkConfig) ([]LinkAction, error) {
	if len(cfg.Targets) == 0 {
		return nil, fmt.Errorf("%w: at least one target directory is required", ErrInvalidConfig)
	}

	m, err := h.LoadManifest()
	if err != nil {
		return nil, err
	}

	wanted := make(map[string]struct{}, len(cfg.Names))
	missing := make(map[string]struct{}, len(cfg.Names))
	for _, n := range cfg.Names {
		wanted[n] = struct{}{}
		missing[n] = struct{}{}
	}
	hasNameFilter := len(wanted) > 0

	var selected []Skill
	for _, s := range m.Skills {
		if !hasNameFilter {
			selected = append(selected, s)
			continue
		}
		if _, ok := wanted[s.Name]; ok {
			selected = append(selected, s)
			delete(missing, s.Name)
		}
	}
	if len(missing) > 0 {
		for mName := range missing {
			return nil, fmt.Errorf("%w: %s", ErrSkillNotFound, mName)
		}
	}

	var actions []LinkAction
	for _, targetDir := range cfg.Targets {
		absTarget, err := filepath.Abs(targetDir)
		if err != nil {
			return nil, fmt.Errorf("%w: target %q: %w", ErrInvalidConfig, targetDir, err)
		}
		if !cfg.Uninstall {
			if err := os.MkdirAll(absTarget, 0o755); err != nil {
				return nil, fmt.Errorf("create target dir %s: %w", absTarget, err)
			}
		}

		for _, s := range selected {
			src := filepath.Join(h.cfg.RepoRoot, filepath.FromSlash(s.Path))
			dst := filepath.Join(absTarget, s.Name)

			if cfg.Uninstall {
				info, err := os.Lstat(dst)
				if err != nil {
					if errors.Is(err, os.ErrNotExist) {
						continue
					}
					return nil, err
				}
				if info.Mode()&os.ModeSymlink == 0 {
					actions = append(actions, LinkAction{Skill: s.Name, Target: dst, Action: "skipped (not symlink)"})
					continue
				}
				resolved, err := filepath.EvalSymlinks(dst)
				if err == nil && strings.HasPrefix(resolved, h.cfg.RepoRoot+string(filepath.Separator)) {
					if err := os.Remove(dst); err != nil {
						return nil, fmt.Errorf("remove symlink %s: %w", dst, err)
					}
					actions = append(actions, LinkAction{Skill: s.Name, Target: dst, Action: "removed"})
				} else {
					actions = append(actions, LinkAction{Skill: s.Name, Target: dst, Action: "skipped (other source)"})
				}
				continue
			}

			if _, err := os.Stat(filepath.Join(src, "SKILL.md")); err != nil {
				return nil, fmt.Errorf("%w: %s missing SKILL.md (run 'skill-hive install %s' first)", ErrInvalidSkill, src, s.Name)
			}

			if info, err := os.Lstat(dst); err == nil {
				if info.Mode()&os.ModeSymlink != 0 {
					cur, _ := os.Readlink(dst)
					if cur == src {
						actions = append(actions, LinkAction{Skill: s.Name, Target: dst, Action: "unchanged"})
						continue
					}
					if !cfg.Force {
						actions = append(actions, LinkAction{Skill: s.Name, Target: dst, Action: "skipped (exists symlink)"})
						continue
					}
					if err := os.Remove(dst); err != nil {
						return nil, fmt.Errorf("remove existing symlink %s: %w", dst, err)
					}
				} else {
					if !cfg.Force {
						actions = append(actions, LinkAction{Skill: s.Name, Target: dst, Action: "skipped (exists copy; use --force)"})
						continue
					}
					backup := fmt.Sprintf("%s.bak.%s", dst, h.cfg.Now().Format("20060102-150405"))
					if err := os.Rename(dst, backup); err != nil {
						return nil, fmt.Errorf("backup %s: %w", dst, err)
					}
					actions = append(actions, LinkAction{Skill: s.Name, Target: backup, Action: "backed up"})
				}
			}

			if err := os.Symlink(src, dst); err != nil {
				return nil, fmt.Errorf("symlink %s -> %s: %w", dst, src, err)
			}
			actions = append(actions, LinkAction{Skill: s.Name, Target: dst, Action: "linked"})
		}
	}

	return actions, nil
}

// CleanConfig configures removing cached external skill directories from disk.
type CleanConfig struct {
	Names []string
	Group string
	All   bool
}

// Clean removes downloaded external skill directories under external/ without modifying skills.manifest.json.
func (h *Hive) Clean(cfg CleanConfig) ([]string, error) {
	m, err := h.LoadManifest()
	if err != nil {
		return nil, err
	}

	if len(cfg.Names) == 0 && strings.TrimSpace(cfg.Group) == "" && !cfg.All {
		return nil, fmt.Errorf("%w: specify skill names, --group, or --all", ErrInvalidConfig)
	}

	wanted := make(map[string]struct{}, len(cfg.Names))
	missing := make(map[string]struct{}, len(cfg.Names))
	for _, n := range cfg.Names {
		wanted[n] = struct{}{}
		missing[n] = struct{}{}
	}
	hasNameFilter := len(wanted) > 0
	groupFilter := strings.TrimSpace(cfg.Group)

	var removed []string
	for _, s := range m.Skills {
		if s.Kind != KindExternal {
			if _, ok := wanted[s.Name]; ok {
				return removed, fmt.Errorf("%w: cannot clean custom skill %s", ErrInvalidConfig, s.Name)
			}
			continue
		}
		match := cfg.All
		if groupFilter != "" && s.Group == groupFilter {
			match = true
		}
		if hasNameFilter {
			if _, ok := wanted[s.Name]; ok {
				match = true
				delete(missing, s.Name)
			} else if groupFilter == "" && !cfg.All {
				match = false
			}
		}
		if !match {
			continue
		}
		absDir := filepath.Join(h.cfg.RepoRoot, filepath.FromSlash(filepath.Clean(s.Path)))
		if _, err := os.Stat(absDir); err == nil {
			if err := os.RemoveAll(absDir); err != nil {
				return removed, fmt.Errorf("remove %s: %w", absDir, err)
			}
			removed = append(removed, s.Name)
		}
	}
	if len(missing) > 0 {
		for mName := range missing {
			return removed, fmt.Errorf("%w: %s", ErrSkillNotFound, mName)
		}
	}
	return removed, nil
}

// GitSyncConfig configures committing and pushing changes to the remote repository.
type GitSyncConfig struct {
	RemoteURL string
	Branch    string
	Message   string
	Push      bool
	DryRun    bool
}

// GitSyncResult reports the git sync actions taken.
type GitSyncResult struct {
	RemoteURL string
	Branch    string
	Committed bool
	Pushed    bool
	Status    string
}

// SyncRemote ensures the git remote is configured, commits staged/unstaged changes, and pushes.
func (h *Hive) SyncRemote(ctx context.Context, cfg GitSyncConfig) (GitSyncResult, error) {
	remoteURL := strings.TrimSpace(cfg.RemoteURL)
	if remoteURL == "" {
		remoteURL = DefaultRemoteURL
	}
	branch := strings.TrimSpace(cfg.Branch)
	if branch == "" {
		branch = DefaultBranch
	}

	res := GitSyncResult{
		RemoteURL: remoteURL,
		Branch:    branch,
	}

	curRemote, err := h.cfg.Runner.Run(ctx, h.cfg.RepoRoot, "git", "remote", "get-url", DefaultRemoteName)
	if err != nil {
		if !cfg.DryRun {
			if _, addErr := h.cfg.Runner.Run(ctx, h.cfg.RepoRoot, "git", "remote", "add", DefaultRemoteName, remoteURL); addErr != nil {
				return res, addErr
			}
		}
	} else if strings.TrimSpace(curRemote) != remoteURL {
		if !cfg.DryRun {
			if _, setErr := h.cfg.Runner.Run(ctx, h.cfg.RepoRoot, "git", "remote", "set-url", DefaultRemoteName, remoteURL); setErr != nil {
				return res, setErr
			}
		}
	}

	statusOut, err := h.cfg.Runner.Run(ctx, h.cfg.RepoRoot, "git", "status", "--short")
	if err != nil {
		return res, err
	}
	res.Status = strings.TrimSpace(statusOut)

	if cfg.DryRun {
		return res, nil
	}

	if res.Status != "" {
		if _, err := h.cfg.Runner.Run(ctx, h.cfg.RepoRoot, "git", "add", "-A"); err != nil {
			return res, err
		}
		msg := strings.TrimSpace(cfg.Message)
		if msg == "" {
			msg = fmt.Sprintf("chore(skills): sync repository (%s)", h.cfg.Now().Format("2006-01-02"))
		}
		if _, err := h.cfg.Runner.Run(ctx, h.cfg.RepoRoot, "git", "commit", "-m", msg); err != nil {
			return res, err
		}
		res.Committed = true
	}

	if cfg.Push {
		if _, err := h.cfg.Runner.Run(ctx, h.cfg.RepoRoot, "git", "branch", "-M", branch); err != nil {
			return res, err
		}
		if _, err := h.cfg.Runner.Run(ctx, h.cfg.RepoRoot, "git", "push", "-u", DefaultRemoteName, branch); err != nil {
			return res, err
		}
		res.Pushed = true
	}

	return res, nil
}
