package hive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var githubRepoRe = regexp.MustCompile(`^(?:https?://github\.com/|git@github\.com:)([^/]+)/([^/#?]+?)(?:\.git)?/?$`)

// ImportConfig configures importing or updating external skills from a GitHub repo or URL.
type ImportConfig struct {
	InputURL   string
	RepoPath   string
	Branch     string
	Names      []string
	Group      string
	GuideURL   string
	Commit     string
	Register   bool
	HTTPClient *http.Client
}

// ImportResult summarizes imported or updated skills.
type ImportResult struct {
	RepoURL string
	Branch  string
	Commit  string
	Skills  []Skill
}

// Import fetches an upstream GitHub repository tarball and imports skills into external/.
func (h *Hive) Import(ctx context.Context, cfg ImportConfig) (ImportResult, error) {
	owner, repo, repoURL, branch, err := h.resolveRepoTarget(ctx, cfg)
	if err != nil {
		return ImportResult{}, err
	}

	commit := strings.TrimSpace(cfg.Commit)
	if commit == "" {
		if latest, fetchErr := fetchLatestCommit(ctx, cfg.HTTPClient, owner, repo, branch); fetchErr == nil {
			commit = latest
		}
	}

	tmpDir, err := os.MkdirTemp("", "skill-hive-import-*")
	if err != nil {
		return ImportResult{}, fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tarPath := filepath.Join(tmpDir, "repo.tar.gz")
	tarRef := "refs/heads/" + url.PathEscape(branch)
	if commit != "" {
		tarRef = url.PathEscape(commit)
	}
	tarURL := fmt.Sprintf("https://codeload.github.com/%s/%s/tar.gz/%s", owner, repo, tarRef)
	if err := downloadFile(ctx, cfg.HTTPClient, tarURL, tarPath); err != nil {
		return ImportResult{}, fmt.Errorf("download tarball: %w", err)
	}

	extractDir := filepath.Join(tmpDir, "extract")
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		return ImportResult{}, fmt.Errorf("create extract dir: %w", err)
	}
	if _, err := h.cfg.Runner.Run(ctx, tmpDir, "tar", "-xzf", tarPath, "-C", extractDir); err != nil {
		return ImportResult{}, err
	}

	rootDir, err := singleSubdir(extractDir)
	if err != nil {
		return ImportResult{}, err
	}

	repoLicense := readLicenseName(filepath.Join(rootDir, "LICENSE"))
	version := readChangelogVersion(filepath.Join(rootDir, "CHANGELOG.md"))

	skillDirs, err := discoverSkillDirs(rootDir, cfg.RepoPath)
	if err != nil {
		return ImportResult{}, err
	}
	if len(skillDirs) == 0 {
		return ImportResult{}, fmt.Errorf("%w: no SKILL.md found in upstream repository", ErrSkillNotFound)
	}

	wanted := make(map[string]struct{}, len(cfg.Names))
	for _, n := range cfg.Names {
		wanted[n] = struct{}{}
	}

	m, err := h.LoadManifest()
	if err != nil {
		return ImportResult{}, err
	}

	byName := make(map[string]int, len(m.Skills))
	for i, s := range m.Skills {
		byName[s.Name] = i
	}

	var imported []Skill
	for _, dir := range skillDirs {
		data, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
		if err != nil {
			return ImportResult{}, fmt.Errorf("read SKILL.md in %s: %w", dir, err)
		}
		fm, err := ParseFrontmatter(data)
		if err != nil {
			return ImportResult{}, fmt.Errorf("parse %s/SKILL.md: %w", dir, err)
		}

		if len(wanted) > 0 {
			if _, ok := wanted[fm.Name]; !ok {
				continue
			}
		}

		relUpstream, err := filepath.Rel(rootDir, dir)
		if err != nil {
			return ImportResult{}, err
		}
		relUpstream = filepath.ToSlash(relUpstream)

		dstRel := KindExternal + "/" + fm.Name
		if !cfg.Register {
			dstAbs := filepath.Join(h.cfg.RepoRoot, KindExternal, fm.Name)
			if err := os.MkdirAll(filepath.Dir(dstAbs), 0o755); err != nil {
				return ImportResult{}, err
			}
			if err := os.RemoveAll(dstAbs); err != nil {
				return ImportResult{}, fmt.Errorf("clean target %s: %w", dstAbs, err)
			}
			if err := copyDir(dir, dstAbs); err != nil {
				return ImportResult{}, fmt.Errorf("copy skill %s: %w", fm.Name, err)
			}
			if _, err := os.Stat(filepath.Join(dstAbs, "LICENSE")); errors.Is(err, os.ErrNotExist) {
				if srcLicense, readErr := os.ReadFile(filepath.Join(rootDir, "LICENSE")); readErr == nil {
					_ = os.WriteFile(filepath.Join(dstAbs, "LICENSE"), srcLicense, 0o644)
				}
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

		skillGroup := strings.TrimSpace(cfg.Group)
		var existingNote string
		if idx, exists := byName[fm.Name]; exists {
			if skillGroup == "" {
				skillGroup = m.Skills[idx].Group
			}
			existingNote = m.Skills[idx].Note
		}

		skill := Skill{
			Name:    fm.Name,
			Kind:    KindExternal,
			Path:    dstRel,
			Group:   skillGroup,
			Version: skillVersion,
			License: skillLicense,
			Note:    existingNote,
			Source: &Source{
				GuideURL:   cfg.GuideURL,
				RepoURL:    repoURL,
				RepoPath:   relUpstream,
				Branch:     branch,
				Commit:     commit,
				ImportedAt: h.cfg.Now().Format("2006-01-02"),
			},
		}

		if idx, exists := byName[fm.Name]; exists {
			m.Skills[idx] = skill
		} else {
			byName[fm.Name] = len(m.Skills)
			m.Skills = append(m.Skills, skill)
		}
		imported = append(imported, skill)
	}

	if len(imported) == 0 {
		return ImportResult{}, fmt.Errorf("%w: matched no skills for filter %v", ErrSkillNotFound, cfg.Names)
	}

	if err := h.SaveManifest(m); err != nil {
		return ImportResult{}, err
	}

	return ImportResult{
		RepoURL: repoURL,
		Branch:  branch,
		Commit:  commit,
		Skills:  imported,
	}, nil
}

// UpdateConfig configures refreshing existing external skills from their recorded upstreams.
type UpdateConfig struct {
	Names      []string
	Group      string
	HTTPClient *http.Client
}

// Update re-imports external skills from the source metadata recorded in skills.manifest.json.
func (h *Hive) Update(ctx context.Context, cfg UpdateConfig) ([]ImportResult, error) {
	return h.syncExternal(ctx, cfg, false)
}

// InstallConfig configures downloading external skills on-demand into external/ using their pinned manifest metadata.
type InstallConfig struct {
	Names      []string
	Group      string
	All        bool
	HTTPClient *http.Client
}

// Install downloads external skills from skills.manifest.json into external/ using each entry's pinned commit/branch and repoPath.
func (h *Hive) Install(ctx context.Context, cfg InstallConfig) ([]ImportResult, error) {
	if len(cfg.Names) == 0 && strings.TrimSpace(cfg.Group) == "" && !cfg.All {
		return nil, fmt.Errorf("%w: specify skill names, --group, or --all", ErrInvalidConfig)
	}
	return h.syncExternal(ctx, UpdateConfig{
		Names:      cfg.Names,
		Group:      cfg.Group,
		HTTPClient: cfg.HTTPClient,
	}, true)
}

func (h *Hive) syncExternal(ctx context.Context, cfg UpdateConfig, pinned bool) ([]ImportResult, error) {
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
	groupFilter := strings.TrimSpace(cfg.Group)

	type repoGroupKey struct {
		repoURL string
		branch  string
		commit  string
	}
	groups := make(map[repoGroupKey][]Skill)
	var order []repoGroupKey

	for _, s := range m.Skills {
		if s.Kind != KindExternal {
			continue
		}
		if groupFilter != "" && s.Group != groupFilter {
			continue
		}
		if hasNameFilter {
			if _, ok := wanted[s.Name]; !ok {
				continue
			}
			delete(missing, s.Name)
		}
		if s.Source == nil || s.Source.RepoURL == "" {
			return nil, fmt.Errorf("%w: skill %s has no source repoUrl", ErrInvalidManifest, s.Name)
		}
		branch := s.Source.Branch
		if branch == "" {
			branch = DefaultBranch
		}
		commit := ""
		if pinned {
			commit = strings.TrimSpace(s.Source.Commit)
		}
		key := repoGroupKey{repoURL: s.Source.RepoURL, branch: branch, commit: commit}
		if _, seen := groups[key]; !seen {
			order = append(order, key)
		}
		groups[key] = append(groups[key], s)
	}

	if len(missing) > 0 {
		for mName := range missing {
			return nil, fmt.Errorf("%w: %s", ErrSkillNotFound, mName)
		}
	}
	if len(order) == 0 {
		return nil, fmt.Errorf("%w: no matching external skills in manifest", ErrSkillNotFound)
	}

	var results []ImportResult
	for _, key := range order {
		skills := groups[key]
		res, err := h.fetchBatchFromArchive(ctx, cfg.HTTPClient, key.repoURL, key.branch, key.commit, skills, pinned)
		if err != nil {
			return results, err
		}
		results = append(results, res)
	}

	return results, nil
}

func (h *Hive) fetchBatchFromArchive(ctx context.Context, client *http.Client, repoURL, branch, pinnedCommit string, skills []Skill, keepPinnedMeta bool) (ImportResult, error) {
	owner, repo, canonicalURL, resolvedBranch, err := h.resolveRepoTarget(ctx, ImportConfig{
		InputURL:   repoURL,
		Branch:     branch,
		HTTPClient: client,
	})
	if err != nil {
		return ImportResult{}, err
	}

	commit := strings.TrimSpace(pinnedCommit)
	if !keepPinnedMeta || commit == "" {
		if latest, fetchErr := fetchLatestCommit(ctx, client, owner, repo, resolvedBranch); fetchErr == nil {
			commit = latest
		}
	}

	tmpDir, err := os.MkdirTemp("", "skill-hive-fetch-*")
	if err != nil {
		return ImportResult{}, fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tarPath := filepath.Join(tmpDir, "repo.tar.gz")
	tarRef := "refs/heads/" + url.PathEscape(resolvedBranch)
	if commit != "" {
		tarRef = url.PathEscape(commit)
	}
	tarURL := fmt.Sprintf("https://codeload.github.com/%s/%s/tar.gz/%s", owner, repo, tarRef)
	if err := downloadFile(ctx, client, tarURL, tarPath); err != nil {
		return ImportResult{}, fmt.Errorf("download tarball: %w", err)
	}

	extractDir := filepath.Join(tmpDir, "extract")
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		return ImportResult{}, fmt.Errorf("create extract dir: %w", err)
	}
	if _, err := h.cfg.Runner.Run(ctx, tmpDir, "tar", "-xzf", tarPath, "-C", extractDir); err != nil {
		return ImportResult{}, err
	}
	rootDir, err := singleSubdir(extractDir)
	if err != nil {
		return ImportResult{}, err
	}

	repoLicense := readLicenseName(filepath.Join(rootDir, "LICENSE"))
	version := readChangelogVersion(filepath.Join(rootDir, "CHANGELOG.md"))

	m, err := h.LoadManifest()
	if err != nil {
		return ImportResult{}, err
	}
	byName := make(map[string]int, len(m.Skills))
	for i, ms := range m.Skills {
		byName[ms.Name] = i
	}

	var updated []Skill
	for _, s := range skills {
		repoPath := ""
		var guideURL string
		if s.Source != nil {
			repoPath = s.Source.RepoPath
			guideURL = s.Source.GuideURL
		}
		dirs, err := discoverSkillDirs(rootDir, repoPath)
		if err != nil {
			return ImportResult{}, err
		}
		var matchedDir string
		var matchedFM Frontmatter
		for _, dir := range dirs {
			data, readErr := os.ReadFile(filepath.Join(dir, "SKILL.md"))
			if readErr != nil {
				continue
			}
			fm, parseErr := ParseFrontmatter(data)
			if parseErr != nil {
				continue
			}
			if repoPath != "" || fm.Name == s.Name {
				matchedDir = dir
				matchedFM = fm
				break
			}
		}
		if matchedDir == "" {
			return ImportResult{}, fmt.Errorf("%w: skill %s not found in %s", ErrSkillNotFound, s.Name, canonicalURL)
		}

		dstAbs := filepath.Join(h.cfg.RepoRoot, filepath.FromSlash(filepath.Clean(s.Path)))
		if err := os.MkdirAll(filepath.Dir(dstAbs), 0o755); err != nil {
			return ImportResult{}, err
		}
		if err := os.RemoveAll(dstAbs); err != nil {
			return ImportResult{}, fmt.Errorf("clean target %s: %w", dstAbs, err)
		}
		if err := copyDir(matchedDir, dstAbs); err != nil {
			return ImportResult{}, fmt.Errorf("copy skill %s: %w", s.Name, err)
		}
		if _, err := os.Stat(filepath.Join(dstAbs, "LICENSE")); errors.Is(err, os.ErrNotExist) {
			if srcLicense, readErr := os.ReadFile(filepath.Join(rootDir, "LICENSE")); readErr == nil {
				_ = os.WriteFile(filepath.Join(dstAbs, "LICENSE"), srcLicense, 0o644)
			}
		}

		if !keepPinnedMeta {
			relUpstream, err := filepath.Rel(rootDir, matchedDir)
			if err != nil {
				return ImportResult{}, err
			}
			skillVersion := version
			if skillVersion == "" {
				skillVersion = matchedFM.Version
			}
			if skillVersion == "" {
				skillVersion = s.Version
			}
			skillLicense := repoLicense
			if skillLicense == "" {
				skillLicense = matchedFM.License
			}
			if skillLicense == "" {
				skillLicense = s.License
			}
			s.Version = skillVersion
			s.License = skillLicense
			s.Source = &Source{
				GuideURL:   guideURL,
				RepoURL:    canonicalURL,
				RepoPath:   filepath.ToSlash(relUpstream),
				Branch:     resolvedBranch,
				Commit:     commit,
				ImportedAt: h.cfg.Now().Format("2006-01-02"),
			}
			if idx, ok := byName[s.Name]; ok {
				m.Skills[idx] = s
			}
		}
		updated = append(updated, s)
	}

	if !keepPinnedMeta {
		if err := h.SaveManifest(m); err != nil {
			return ImportResult{}, err
		}
	}

	return ImportResult{
		RepoURL: canonicalURL,
		Branch:  resolvedBranch,
		Commit:  commit,
		Skills:  updated,
	}, nil
}

func (h *Hive) resolveRepoTarget(ctx context.Context, cfg ImportConfig) (owner, repo, repoURL, branch string, err error) {
	raw := strings.TrimSpace(cfg.InputURL)
	if raw == "" {
		return "", "", "", "", fmt.Errorf("%w: import url is required", ErrInvalidConfig)
	}

	branch = strings.TrimSpace(cfg.Branch)
	if branch == "" {
		branch = DefaultBranch
	}

	if m := githubRepoRe.FindStringSubmatch(raw); len(m) == 3 {
		owner, repo = m[1], m[2]
		return owner, repo, fmt.Sprintf("https://github.com/%s/%s", owner, repo), branch, nil
	}

	// Support owner/repo shorthand.
	if parts := strings.Split(strings.Trim(raw, "/"), "/"); len(parts) == 2 && !strings.Contains(raw, "://") && !strings.Contains(raw, ".") {
		owner, repo = parts[0], parts[1]
		return owner, repo, fmt.Sprintf("https://github.com/%s/%s", owner, repo), branch, nil
	}

	// Treat as a guide/docs webpage and discover the first github.com/<owner>/<repo> link.
	body, err := fetchText(ctx, cfg.HTTPClient, raw)
	if err != nil {
		return "", "", "", "", fmt.Errorf("fetch page %s: %w", raw, err)
	}
	re := regexp.MustCompile(`https://github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)`)
	for _, match := range re.FindAllStringSubmatch(body, -1) {
		candOwner, candRepo := match[1], strings.TrimSuffix(match[2], ".git")
		if candOwner == "sponsors" || candOwner == "orgs" || candOwner == "topics" {
			continue
		}
		return candOwner, candRepo, fmt.Sprintf("https://github.com/%s/%s", candOwner, candRepo), branch, nil
	}

	return "", "", "", "", fmt.Errorf("%w: could not resolve GitHub repository from %q", ErrInvalidConfig, raw)
}

func httpClientOrDefault(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return &http.Client{Timeout: 180 * time.Second}
}

func fetchText(ctx context.Context, client *http.Client, rawURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "skill-hive-cli/1.0")
	resp, err := httpClientOrDefault(client).Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func downloadFile(ctx context.Context, client *http.Client, rawURL, dst string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "skill-hive-cli/1.0")
	resp, err := httpClientOrDefault(client).Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if _, err := io.Copy(f, resp.Body); err != nil {
		return err
	}
	return f.Close()
}

func fetchLatestCommit(ctx context.Context, client *http.Client, owner, repo, branch string) (string, error) {
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/commits/%s", owner, repo, url.PathEscape(branch))
	body, err := fetchText(ctx, client, apiURL)
	if err != nil {
		return "", err
	}
	var payload struct {
		SHA string `json:"sha"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		return "", err
	}
	return payload.SHA, nil
}

func singleSubdir(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, ent := range entries {
		if ent.IsDir() {
			return filepath.Join(dir, ent.Name()), nil
		}
	}
	return "", fmt.Errorf("%w: extracted archive contained no directory", ErrInvalidSkill)
}

func discoverSkillDirs(rootDir, repoPath string) ([]string, error) {
	if strings.TrimSpace(repoPath) != "" {
		target := filepath.Join(rootDir, filepath.FromSlash(strings.Trim(repoPath, "/")))
		if _, err := os.Stat(filepath.Join(target, "SKILL.md")); err == nil {
			return []string{target}, nil
		}
		return nil, fmt.Errorf("%w: SKILL.md not found at %s", ErrSkillNotFound, repoPath)
	}

	var dirs []string
	skillsSub := filepath.Join(rootDir, "skills")
	if entries, err := os.ReadDir(skillsSub); err == nil {
		for _, ent := range entries {
			if ent.IsDir() {
				cand := filepath.Join(skillsSub, ent.Name())
				if _, err := os.Stat(filepath.Join(cand, "SKILL.md")); err == nil {
					dirs = append(dirs, cand)
				}
			}
		}
	}
	if len(dirs) > 0 {
		return dirs, nil
	}

	if _, err := os.Stat(filepath.Join(rootDir, "SKILL.md")); err == nil {
		return []string{rootDir}, nil
	}
	return nil, nil
}

func readLicenseName(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	first := strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0])
	if strings.Contains(strings.ToUpper(first), "MIT") {
		return "MIT"
	}
	if strings.Contains(strings.ToUpper(first), "APACHE") {
		return "Apache-2.0"
	}
	return first
}

var semverHeadingRe = regexp.MustCompile(`(?m)^##\s+v?(\d+\.\d+\.\d+)\b`)

func readChangelogVersion(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if m := semverHeadingRe.FindSubmatch(b); len(m) == 2 {
		return string(m[1])
	}
	return ""
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(linkTarget, target)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			_ = out.Close()
			return err
		}
		return out.Close()
	})
}
