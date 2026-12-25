package hive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeRunner struct {
	calls [][]string
	fn    func(ctx context.Context, dir, name string, args ...string) (string, error)
}

func (f *fakeRunner) Run(ctx context.Context, dir, name string, args ...string) (string, error) {
	call := append([]string{dir, name}, args...)
	f.calls = append(f.calls, call)
	if f.fn != nil {
		return f.fn(ctx, dir, name, args...)
	}
	return "", nil
}

func newTestHive(t *testing.T, runner Runner) *Hive {
	t.Helper()
	root := t.TempDir()
	h, err := New(Config{
		RepoRoot: root,
		Runner:   runner,
		Now:      func() time.Time { return time.Date(2026, 12, 21, 11, 30, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("New() unexpected error: %v", err)
	}
	return h
}

func TestParseFrontmatter(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    Frontmatter
		wantErr error
	}{
		{
			name:  "single line quoted",
			input: "---\nname: taste-copywriting\ndescription: \"Write plain copy.\"\n---\n# Body\n",
			want:  Frontmatter{Name: "taste-copywriting", Description: "Write plain copy."},
		},
		{
			name:  "folded block scalar",
			input: "---\nname: design-taste-frontend\ndescription: >-\n  Design distinctive websites\n  and dashboards.\n---\n",
			want:  Frontmatter{Name: "design-taste-frontend", Description: "Design distinctive websites and dashboards."},
		},
		{
			name:  "nested metadata version and license",
			input: "---\nname: golang-modernize\ndescription: Modernize Go code\nlicense: MIT\nmetadata:\n  author: samber\n  version: \"1.5.1\"\n---\n",
			want:  Frontmatter{Name: "golang-modernize", Description: "Modernize Go code", Version: "1.5.1", License: "MIT"},
		},
		{
			name:    "missing opening delimiter",
			input:   "name: bad\n---\n",
			wantErr: ErrInvalidSkill,
		},
		{
			name:    "missing closing delimiter",
			input:   "---\nname: bad\n",
			wantErr: ErrInvalidSkill,
		},
		{
			name:    "invalid skill name",
			input:   "---\nname: Bad_Name\n---\n",
			wantErr: ErrInvalidSkill,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseFrontmatter([]byte(tc.input))
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ParseFrontmatter() error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseFrontmatter() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ParseFrontmatter() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func FuzzParseFrontmatter(f *testing.F) {
	f.Add([]byte("---\nname: demo-skill\ndescription: hello\n---\n"))
	f.Add([]byte("---\nname: broken\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = ParseFrontmatter(data)
	})
}

func TestCreateCustomAndDoctor(t *testing.T) {
	h := newTestHive(t, &fakeRunner{})

	created, err := h.CreateCustom(NewCustomConfig{
		Name:        "my-skill",
		Description: "My custom workflow",
	})
	if err != nil {
		t.Fatalf("CreateCustom() error: %v", err)
	}
	if created.Kind != KindCustom || created.Path != "custom/my-skill" {
		t.Fatalf("CreateCustom() = %+v", created)
	}

	if _, err := h.CreateCustom(NewCustomConfig{Name: "my-skill"}); !errors.Is(err, ErrSkillExists) {
		t.Fatalf("duplicate CreateCustom() error = %v, want ErrSkillExists", err)
	}

	rep, err := h.Doctor()
	if err != nil {
		t.Fatalf("Doctor() error: %v", err)
	}
	if rep.HasErrors || !rep.ManifestPresent || len(rep.Skills) != 1 {
		t.Fatalf("Doctor() unexpected report: %+v", rep)
	}

	// Add an unindexed skill directory on disk and verify doctor detects it.
	unindexed := filepath.Join(h.RepoRoot(), KindExternal, "orphan-skill")
	if err := os.MkdirAll(unindexed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unindexed, "SKILL.md"), []byte("---\nname: orphan-skill\ndescription: orphan\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err = h.Doctor()
	if err != nil {
		t.Fatalf("Doctor() error: %v", err)
	}
	if !rep.HasErrors || len(rep.UnindexedPaths) != 1 || rep.UnindexedPaths[0] != "external/orphan-skill" {
		t.Fatalf("Doctor() should report unindexed path, got: %+v", rep)
	}
}

func TestLinkAndUninstall(t *testing.T) {
	h := newTestHive(t, &fakeRunner{})
	if _, err := h.CreateCustom(NewCustomConfig{Name: "alpha"}); err != nil {
		t.Fatal(err)
	}

	target := filepath.Join(t.TempDir(), "agent-skills")
	actions, err := h.Link(LinkConfig{Targets: []string{target}})
	if err != nil {
		t.Fatalf("Link() error: %v", err)
	}
	if len(actions) != 1 || actions[0].Action != "linked" {
		t.Fatalf("Link() actions = %+v", actions)
	}

	linkDst := filepath.Join(target, "alpha")
	gotTarget, err := os.Readlink(linkDst)
	if err != nil {
		t.Fatalf("Readlink(%s) error: %v", linkDst, err)
	}
	wantTarget := filepath.Join(h.RepoRoot(), "custom", "alpha")
	if gotTarget != wantTarget {
		t.Fatalf("symlink target = %q, want %q", gotTarget, wantTarget)
	}

	// Re-link should report unchanged.
	actions, err = h.Link(LinkConfig{Targets: []string{target}})
	if err != nil {
		t.Fatalf("Link() repeat error: %v", err)
	}
	if len(actions) != 1 || actions[0].Action != "unchanged" {
		t.Fatalf("Link() repeat actions = %+v", actions)
	}

	// Uninstall removes the link owned by skill-hive.
	actions, err = h.Link(LinkConfig{Targets: []string{target}, Uninstall: true})
	if err != nil {
		t.Fatalf("Link(Uninstall) error: %v", err)
	}
	if len(actions) != 1 || actions[0].Action != "removed" {
		t.Fatalf("Link(Uninstall) actions = %+v", actions)
	}
	if _, err := os.Lstat(linkDst); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected symlink removed, got err=%v", err)
	}
}

func TestSyncRemote(t *testing.T) {
	runner := &fakeRunner{
		fn: func(_ context.Context, _ string, name string, args ...string) (string, error) {
			if name == "git" && len(args) >= 2 && args[0] == "remote" && args[1] == "get-url" {
				return "", errors.New("not found")
			}
			if name == "git" && len(args) >= 1 && args[0] == "status" {
				return "?? skills.manifest.json\n", nil
			}
			return "", nil
		},
	}
	h := newTestHive(t, runner)

	res, err := h.SyncRemote(context.Background(), GitSyncConfig{Push: true})
	if err != nil {
		t.Fatalf("SyncRemote() error: %v", err)
	}
	if !res.Committed || !res.Pushed || res.RemoteURL != DefaultRemoteURL {
		t.Fatalf("SyncRemote() = %+v", res)
	}

	var cmds []string
	for _, call := range runner.calls {
		cmds = append(cmds, strings.Join(call[1:], " "))
	}
	joined := strings.Join(cmds, "\n")
	for _, expect := range []string{
		"git remote add origin " + DefaultRemoteURL,
		"git add -A",
		"git commit -m",
		"git push -u origin main",
	} {
		if !strings.Contains(joined, expect) {
			t.Fatalf("expected git call %q in:\n%s", expect, joined)
		}
	}
}

func TestResolveRepoTargetFromGuidePage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<a href="https://github.com/Leonxlnx/taste-skill">GitHub</a>`))
	}))
	defer srv.Close()

	h := newTestHive(t, &fakeRunner{})
	owner, repo, repoURL, branch, err := h.resolveRepoTarget(context.Background(), ImportConfig{
		InputURL:   srv.URL + "/guide",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("resolveRepoTarget() error: %v", err)
	}
	if owner != "Leonxlnx" || repo != "taste-skill" || repoURL != "https://github.com/Leonxlnx/taste-skill" || branch != "main" {
		t.Fatalf("unexpected target: %s/%s (%s @ %s)", owner, repo, repoURL, branch)
	}
}

func TestSaveManifestDeterministicSort(t *testing.T) {
	h := newTestHive(t, &fakeRunner{})
	err := h.SaveManifest(Manifest{
		SchemaVersion: 1,
		Skills: []Skill{
			{Name: "z-ext", Kind: KindExternal, Path: "external/z-ext"},
			{Name: "b-custom", Kind: KindCustom, Path: "custom/b-custom"},
			{Name: "a-ext", Kind: KindExternal, Path: "external/a-ext"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(h.ManifestPath())
	if err != nil {
		t.Fatal(err)
	}
	idxCustom := bytes.Index(raw, []byte("b-custom"))
	idxA := bytes.Index(raw, []byte("a-ext"))
	idxZ := bytes.Index(raw, []byte("z-ext"))
	if !(idxCustom < idxA && idxA < idxZ) {
		t.Fatalf("manifest order not deterministic:\n%s", string(raw))
	}
}

type rewriteTransport struct {
	base   http.RoundTripper
	target string
}

func (r *rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	cloned.URL.Scheme = "http"
	cloned.URL.Host = strings.TrimPrefix(r.target, "http://")
	return r.base.RoundTrip(cloned)
}

func makeTestTarGz(t *testing.T, prefix string, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for rel, content := range files {
		name := prefix + "/" + rel
		hdr := &tar.Header{
			Name: name,
			Mode: 0o644,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestLightweightRegisterInstallCleanAndDoctor(t *testing.T) {
	tarBytes := makeTestTarGz(t, "demo-repo-abc1234", map[string]string{
		"LICENSE":               "MIT License\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha skill\n---\n# Alpha\n",
		"skills/beta/SKILL.md":  "---\nname: beta\ndescription: Beta skill\n---\n# Beta\n",
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/commits/") {
			_, _ = w.Write([]byte(`{"sha":"abc1234567890"}`))
			return
		}
		_, _ = w.Write(tarBytes)
	}))
	defer srv.Close()

	client := &http.Client{Transport: &rewriteTransport{base: srv.Client().Transport, target: srv.URL}}
	h, err := New(Config{
		RepoRoot: t.TempDir(),
		Now:      func() time.Time { return time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}

	// Register only: updates manifest, leaves external/ empty.
	reg, err := h.Import(context.Background(), ImportConfig{
		InputURL:   "demo/repo",
		Group:      "workflow",
		Names:      []string{"alpha"},
		Register:   true,
		HTTPClient: client,
	})
	if err != nil {
		t.Fatalf("register Import() error: %v", err)
	}
	if len(reg.Skills) != 1 || reg.Skills[0].Group != "workflow" {
		t.Fatalf("unexpected register result: %+v", reg)
	}
	if h.IsInstalled(reg.Skills[0]) {
		t.Fatalf("expected alpha not installed on disk during register")
	}

	// Doctor in default mode treats uninstalled external cache as healthy.
	rep, err := h.Doctor()
	if err != nil {
		t.Fatalf("Doctor() error: %v", err)
	}
	if rep.HasErrors || len(rep.Skills) != 1 || !rep.Skills[0].Optional {
		t.Fatalf("Doctor() unexpected report: %+v", rep)
	}

	// Doctor with VerifyDisk flags missing cache.
	repStrict, err := h.Doctor(DoctorConfig{VerifyDisk: true})
	if err != nil {
		t.Fatalf("Doctor(VerifyDisk) error: %v", err)
	}
	if !repStrict.HasErrors {
		t.Fatalf("Doctor(VerifyDisk) expected HasErrors=true")
	}

	// Install on-demand single skill by name (must only install that 1 skill, not all).
	single, err := h.Install(context.Background(), InstallConfig{
		Names:      []string{"alpha"},
		HTTPClient: client,
	})
	if err != nil {
		t.Fatalf("single Install() error: %v", err)
	}
	if len(single) != 1 || len(single[0].Skills) != 1 || single[0].Skills[0].Name != "alpha" {
		t.Fatalf("single Install() downloaded wrong skills: %+v", single)
	}

	// Clean single skill and verify group install.
	if _, err := h.Clean(CleanConfig{Names: []string{"alpha"}}); err != nil {
		t.Fatalf("single Clean() error: %v", err)
	}

	// Install on-demand by group.
	installed, err := h.Install(context.Background(), InstallConfig{
		Group:      "workflow",
		HTTPClient: client,
	})
	if err != nil {
		t.Fatalf("Install() error: %v", err)
	}
	if len(installed) != 1 || !h.IsInstalled(reg.Skills[0]) {
		t.Fatalf("expected alpha installed on disk, got %+v", installed)
	}

	// Clean cached files keeps manifest intact.
	removed, err := h.Clean(CleanConfig{Group: "workflow"})
	if err != nil {
		t.Fatalf("Clean() error: %v", err)
	}
	if len(removed) != 1 || removed[0] != "alpha" {
		t.Fatalf("Clean() removed = %v", removed)
	}
	if h.IsInstalled(reg.Skills[0]) {
		t.Fatalf("expected alpha removed from disk")
	}
	listAfter, err := h.List("", "workflow")
	if err != nil || len(listAfter) != 1 {
		t.Fatalf("expected manifest entry retained after clean, got %v, err=%v", listAfter, err)
	}
}

func TestFetchFromLocalGitRepoWithoutRegistration(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	src := t.TempDir()
	skillDir := filepath.Join(src, "skills", "foo-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	skillMD := "---\nname: foo-skill\ndescription: \"Foo skill.\"\nlicense: MIT\n---\n# Foo\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(skillMD), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "LICENSE"), []byte("MIT License\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := ExecRunner{}
	for _, args := range [][]string{
		{"init", "--quiet", src},
		{"-C", src, "config", "user.email", "test@example.com"},
		{"-C", src, "config", "user.name", "Test"},
		{"-C", src, "add", "-A"},
		{"-C", src, "commit", "--quiet", "-m", "init"},
	} {
		if _, err := runner.Run(context.Background(), src, "git", args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}

	h := newTestHive(t, runner)
	outDir := t.TempDir()
	res, err := h.Fetch(context.Background(), FetchConfig{InputURL: src, OutDir: outDir})
	if err != nil {
		t.Fatalf("Fetch() unexpected error: %v", err)
	}
	if len(res.Skills) != 1 || res.Skills[0].Name != "foo-skill" {
		t.Fatalf("unexpected fetched skills: %+v", res.Skills)
	}
	if res.Commit == "" {
		t.Fatalf("expected commit sha in result")
	}
	dst := filepath.Join(outDir, "foo-skill")
	if _, err := os.Stat(filepath.Join(dst, "SKILL.md")); err != nil {
		t.Fatalf("SKILL.md not downloaded: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "LICENSE")); err != nil {
		t.Fatalf("LICENSE not copied: %v", err)
	}
	if _, err := os.Stat(h.ManifestPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Fetch must not create/update manifest")
	}
}
