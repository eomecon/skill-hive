package hive

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FetchConfig configures downloading skills from any git repository without
// registering them in skills.manifest.json.
type FetchConfig struct {
	// InputURL is any git-cloneable URL (https/ssh/git/file/local path).
	// Self-hosted GitLab, Gitea, Forgejo, Bitbucket, GitHub Enterprise and
	// local repositories are supported through the git CLI.
	InputURL string
	// RepoPath optionally points to a single skill directory inside the repo.
	RepoPath string
	// Branch is an optional branch, tag, or commit ref. Empty uses the default HEAD.
	Branch string
	// Names optionally filters skills by frontmatter name.
	Names []string
	// OutDir is the destination root; each skill is written to <OutDir>/<name>.
	// Empty defaults to <repoRoot>/external.
	OutDir string
}

// FetchedSkill describes one downloaded skill directory.
type FetchedSkill struct {
	Name    string
	Path    string
	Version string
	License string
}

// FetchResult summarizes a Fetch operation.
type FetchResult struct {
	RepoURL string
	Branch  string
	Commit  string
	OutDir  string
	Skills  []FetchedSkill
}

// Fetch clones an arbitrary git repository (including self-hosted or local
// ones), discovers SKILL.md directories, and copies them to OutDir without
// modifying skills.manifest.json.
func (h *Hive) Fetch(ctx context.Context, cfg FetchConfig) (FetchResult, error) {
	raw := strings.TrimSpace(cfg.InputURL)
	if raw == "" {
		return FetchResult{}, fmt.Errorf("%w: fetch url or local path is required", ErrInvalidConfig)
	}

	cloneURL := raw
	if fi, err := os.Stat(raw); err == nil && fi.IsDir() {
		abs, absErr := filepath.Abs(raw)
		if absErr != nil {
			return FetchResult{}, fmt.Errorf("%w: resolve local path: %w", ErrInvalidConfig, absErr)
		}
		cloneURL = abs
	}

	tmpDir, err := os.MkdirTemp("", "skill-hive-download-*")
	if err != nil {
		return FetchResult{}, fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	cloneDir := filepath.Join(tmpDir, "repo")
	ref := strings.TrimSpace(cfg.Branch)
	if err := h.cloneRepo(ctx, tmpDir, cloneDir, cloneURL, ref); err != nil {
		return FetchResult{}, err
	}

	commit, _ := h.cfg.Runner.Run(ctx, cloneDir, "git", "rev-parse", "HEAD")
	commit = strings.TrimSpace(commit)

	branch := ref
	if branch == "" {
		if out, branchErr := h.cfg.Runner.Run(ctx, cloneDir, "git", "rev-parse", "--abbrev-ref", "HEAD"); branchErr == nil {
			branch = strings.TrimSpace(out)
		}
	}
	if branch == "HEAD" {
		branch = ""
	}

	skillDirs, err := discoverSkillDirs(cloneDir, cfg.RepoPath)
	if err != nil {
		return FetchResult{}, err
	}
	if len(skillDirs) == 0 {
		return FetchResult{}, fmt.Errorf("%w: no SKILL.md found in %s", ErrSkillNotFound, cloneURL)
	}

	wanted := make(map[string]struct{}, len(cfg.Names))
	for _, n := range cfg.Names {
		wanted[n] = struct{}{}
	}

	outDir := strings.TrimSpace(cfg.OutDir)
	if outDir == "" {
		outDir = filepath.Join(h.cfg.RepoRoot, KindExternal)
	} else {
		abs, absErr := filepath.Abs(outDir)
		if absErr != nil {
			return FetchResult{}, fmt.Errorf("%w: resolve output dir: %w", ErrInvalidConfig, absErr)
		}
		outDir = abs
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return FetchResult{}, fmt.Errorf("create output dir %s: %w", outDir, err)
	}

	repoLicense := readLicenseName(filepath.Join(cloneDir, "LICENSE"))
	version := readChangelogVersion(filepath.Join(cloneDir, "CHANGELOG.md"))

	var fetched []FetchedSkill
	for _, dir := range skillDirs {
		data, readErr := os.ReadFile(filepath.Join(dir, "SKILL.md"))
		if readErr != nil {
			return FetchResult{}, fmt.Errorf("read SKILL.md in %s: %w", dir, readErr)
		}
		fm, parseErr := ParseFrontmatter(data)
		if parseErr != nil {
			return FetchResult{}, fmt.Errorf("parse %s/SKILL.md: %w", dir, parseErr)
		}
		if len(wanted) > 0 {
			if _, ok := wanted[fm.Name]; !ok {
				continue
			}
		}

		dst := filepath.Join(outDir, fm.Name)
		if err := os.RemoveAll(dst); err != nil {
			return FetchResult{}, fmt.Errorf("clean target %s: %w", dst, err)
		}
		if err := copyDir(dir, dst); err != nil {
			return FetchResult{}, fmt.Errorf("copy skill %s: %w", fm.Name, err)
		}
		if _, statErr := os.Stat(filepath.Join(dst, "LICENSE")); errors.Is(statErr, os.ErrNotExist) {
			if srcLicense, licenseErr := os.ReadFile(filepath.Join(cloneDir, "LICENSE")); licenseErr == nil {
				_ = os.WriteFile(filepath.Join(dst, "LICENSE"), srcLicense, 0o644)
			}
		}

		skillVersion := version
		if skillVersion == "" {
			skillVersion = fm.Version
		}
		skillLicense := repoLicense
		if skillLicense == "" {
			skillLicense = fm.License
		}

		fetched = append(fetched, FetchedSkill{
			Name:    fm.Name,
			Path:    dst,
			Version: skillVersion,
			License: skillLicense,
		})
	}

	if len(fetched) == 0 {
		return FetchResult{}, fmt.Errorf("%w: matched no skills for filter %v", ErrSkillNotFound, cfg.Names)
	}

	return FetchResult{
		RepoURL: cloneURL,
		Branch:  branch,
		Commit:  commit,
		OutDir:  outDir,
		Skills:  fetched,
	}, nil
}

func (h *Hive) cloneRepo(ctx context.Context, workDir, cloneDir, cloneURL, ref string) error {
	args := []string{"clone", "--depth", "1"}
	if ref != "" {
		args = append(args, "--branch", ref)
	}
	args = append(args, "--", cloneURL, cloneDir)
	if _, err := h.cfg.Runner.Run(ctx, workDir, "git", args...); err == nil {
		return nil
	} else if ref == "" {
		return err
	}

	// Fallback for commit SHAs and other refs that --branch cannot resolve.
	_ = os.RemoveAll(cloneDir)
	if _, err := h.cfg.Runner.Run(ctx, workDir, "git", "init", "--quiet", cloneDir); err != nil {
		return err
	}
	if _, err := h.cfg.Runner.Run(ctx, cloneDir, "git", "remote", "add", "origin", cloneURL); err != nil {
		return err
	}
	if _, err := h.cfg.Runner.Run(ctx, cloneDir, "git", "fetch", "--depth", "1", "origin", ref); err != nil {
		return err
	}
	if _, err := h.cfg.Runner.Run(ctx, cloneDir, "git", "checkout", "--quiet", "FETCH_HEAD"); err != nil {
		return err
	}
	return nil
}
