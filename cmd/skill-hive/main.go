package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/eomecon/skill-hive/pkg/hive"
)

const usageText = `skill-hive - CLI to maintain external & custom agent skills (manifest-driven)

Usage:
  skill-hive [--repo <dir>] <command> [flags] [args]

Commands:
  list [--kind external|custom] [--group <g>]    List managed skills from skills.manifest.json
  register <url|owner/repo> [flags]              Register external skill metadata into manifest without keeping files
  install [name ...] [--group <g>] [--all]       Download external skill(s) into external/ cache from manifest
  clean [name ...] [--group <g>] [--all]         Remove cached external skill directories from disk
  import <url|owner/repo> [flags]                Register and immediately install external skill(s)
  fetch <git-url|path> [flags]                   Download skill(s) from any git repo (self-hosted/local ok) without registering
  update [name ...] [--group <g>]                Refresh external skills to latest upstream & update manifest
  new <name> [--desc "..."] [--group <g>]        Scaffold a new custom skill in custom/<name>
  doctor [--verify-disk]                         Validate manifest, frontmatter & custom/external layout
  link [name ...] [--group <g>] [flags]          Symlink skills into agent directories (auto-installs missing cache)
  sync [--remote <url>] [--branch main] [--push] [--dry-run] [-m "msg"]
                                                 Configure origin, commit changes, and optionally push
`

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		var exitErr *exitCodeError
		if errors.As(err, &exitErr) {
			if exitErr.msg != "" {
				_, _ = fmt.Fprintln(os.Stderr, exitErr.msg)
			}
			os.Exit(exitErr.code)
		}
		_, _ = fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

type exitCodeError struct {
	code int
	msg  string
}

func (e *exitCodeError) Error() string { return e.msg }

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	rootFlags := flag.NewFlagSet("skill-hive", flag.ContinueOnError)
	rootFlags.SetOutput(stderr)
	repoFlag := rootFlags.String("repo", "", "path to skill-hive repository root (defaults to auto-detect from cwd)")
	rootFlags.Usage = func() { _, _ = fmt.Fprint(stderr, usageText) }

	if err := rootFlags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	rest := rootFlags.Args()
	if len(rest) == 0 {
		_, _ = fmt.Fprint(stdout, usageText)
		return nil
	}

	repoRoot, err := resolveRepoRoot(*repoFlag)
	if err != nil {
		return err
	}
	h, err := hive.New(hive.Config{RepoRoot: repoRoot})
	if err != nil {
		return err
	}

	cmd, cmdArgs := rest[0], rest[1:]
	switch cmd {
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(stdout, usageText)
		return nil
	case "list":
		return runList(h, cmdArgs, stdout, stderr)
	case "register":
		return runImport(ctx, h, cmdArgs, true, stdout, stderr)
	case "install":
		return runInstall(ctx, h, cmdArgs, stdout, stderr)
	case "clean":
		return runClean(h, cmdArgs, stdout, stderr)
	case "import":
		return runImport(ctx, h, cmdArgs, false, stdout, stderr)
	case "fetch", "download":
		return runFetch(ctx, h, cmdArgs, stdout, stderr)
	case "update":
		return runUpdate(ctx, h, cmdArgs, stdout, stderr)
	case "new":
		return runNew(h, cmdArgs, stdout, stderr)
	case "doctor":
		return runDoctor(h, cmdArgs, stdout, stderr)
	case "link":
		return runLink(ctx, h, cmdArgs, stdout, stderr)
	case "sync":
		return runSync(ctx, h, cmdArgs, stdout, stderr)
	default:
		return fmt.Errorf("unknown command %q (run 'skill-hive help')", cmd)
	}
}

func resolveRepoRoot(explicit string) (string, error) {
	if strings.TrimSpace(explicit) != "" {
		return explicit, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	dir := cwd
	for {
		if _, err := os.Stat(filepath.Join(dir, hive.ManifestFileName)); err == nil {
			return dir, nil
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return cwd, nil
		}
		dir = parent
	}
}

// reorderFlags places flag arguments before positional arguments so Go's stdlib
// flag.FlagSet accepts `skill-hive import <repo> --skill a,b` cleanly.
// Pass a set of known boolean flag names (without leading dashes) so boolean
// flags like `--all` do not swallow the following positional argument.
func reorderFlags(args []string, boolFlags ...string) []string {
	isBool := make(map[string]struct{}, len(boolFlags))
	for _, b := range boolFlags {
		isBool[b] = struct{}{}
	}
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if _, ok := isBool[name]; !ok && !strings.Contains(a, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				flags = append(flags, args[i+1])
				i++
			}
			continue
		}
		pos = append(pos, a)
	}
	return append(flags, pos...)
}

func runList(h *hive.Hive, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	kind := fs.String("kind", "", "filter by kind (external|custom)")
	group := fs.String("group", "", "filter by group")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	skills, err := h.List(*kind, *group)
	if err != nil {
		return err
	}
	if len(skills) == 0 {
		_, _ = fmt.Fprintln(stdout, "(no skills)")
		return nil
	}
	for _, s := range skills {
		ver := s.Version
		if ver == "" {
			ver = "-"
		}
		grp := s.Group
		if grp == "" {
			grp = "-"
		}
		state := "installed"
		if s.Kind == hive.KindExternal && !h.IsInstalled(s) {
			state = "remote"
		} else if s.Kind == hive.KindCustom && !h.IsInstalled(s) {
			state = "missing"
		}
		src := ""
		if s.Source != nil && s.Source.RepoURL != "" {
			shortCommit := s.Source.Commit
			if len(shortCommit) > 7 {
				shortCommit = shortCommit[:7]
			}
			src = fmt.Sprintf("  %s@%s", s.Source.RepoURL, shortCommit)
		}
		_, _ = fmt.Fprintf(stdout, "%-28s %-9s %-14s %-9s %-8s %s%s\n", s.Name, s.Kind, grp, state, ver, s.Path, src)
	}
	return nil
}

func runImport(ctx context.Context, h *hive.Hive, args []string, registerOnly bool, stdout, stderr io.Writer) error {
	cmdName := "import"
	if registerOnly {
		cmdName = "register"
	}
	fs := flag.NewFlagSet(cmdName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	branch := fs.String("branch", hive.DefaultBranch, "upstream branch")
	repoPath := fs.String("path", "", "upstream subpath to a single skill directory")
	guideURL := fs.String("guide", "", "optional guide/documentation URL to record")
	group := fs.String("group", "", "optional group tag (e.g. go, workflow, ui, docs)")
	commit := fs.String("commit", "", "optional pinned commit SHA")
	skillsFilter := fs.String("skill", "", "comma-separated skill names to import")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: skill-hive %s <url|owner/repo> [--branch main] [--path subdir] [--group name] [--skill a,b]", cmdName)
	}
	var names []string
	if strings.TrimSpace(*skillsFilter) != "" {
		for _, part := range strings.Split(*skillsFilter, ",") {
			if p := strings.TrimSpace(part); p != "" {
				names = append(names, p)
			}
		}
	}
	res, err := h.Import(ctx, hive.ImportConfig{
		InputURL: fs.Arg(0),
		RepoPath: *repoPath,
		Branch:   *branch,
		Names:    names,
		Group:    *group,
		GuideURL: *guideURL,
		Commit:   *commit,
		Register: registerOnly,
	})
	if err != nil {
		return err
	}
	verb := "imported  "
	if registerOnly {
		verb = "registered"
	}
	for _, s := range res.Skills {
		_, _ = fmt.Fprintf(stdout, "%s %-26s -> %s (group=%s version=%s)\n", verb, s.Name, s.Path, s.Group, s.Version)
	}
	return nil
}

func runFetch(ctx context.Context, h *hive.Hive, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	branch := fs.String("branch", "", "branch, tag, or commit to download (default: repo HEAD)")
	repoPath := fs.String("path", "", "subpath inside the repository holding a single skill")
	skillsFilter := fs.String("skill", "", "comma-separated skill names to download")
	outDir := fs.String("out", "", "output directory root (default: <repo>/external)")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: skill-hive fetch <git-url|path> [--branch <ref>] [--path subdir] [--skill a,b] [--out dir]")
	}
	var names []string
	if strings.TrimSpace(*skillsFilter) != "" {
		for _, part := range strings.Split(*skillsFilter, ",") {
			if p := strings.TrimSpace(part); p != "" {
				names = append(names, p)
			}
		}
	}
	res, err := h.Fetch(ctx, hive.FetchConfig{
		InputURL: fs.Arg(0),
		RepoPath: *repoPath,
		Branch:   *branch,
		Names:    names,
		OutDir:   *outDir,
	})
	if err != nil {
		return err
	}
	for _, s := range res.Skills {
		_, _ = fmt.Fprintf(stdout, "downloaded %-24s -> %s (commit=%s version=%s)\n", s.Name, s.Path, res.Commit, s.Version)
	}
	return nil
}

func runInstall(ctx context.Context, h *hive.Hive, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	group := fs.String("group", "", "install all external skills in a group")
	all := fs.Bool("all", false, "install all external skills in manifest")
	if err := fs.Parse(reorderFlags(args, "all", "h", "help")); err != nil {
		return err
	}
	results, err := h.Install(ctx, hive.InstallConfig{
		Names: fs.Args(),
		Group: *group,
		All:   *all,
	})
	if err != nil {
		return err
	}
	for _, res := range results {
		for _, s := range res.Skills {
			_, _ = fmt.Fprintf(stdout, "installed %-26s -> %s (%s)\n", s.Name, s.Path, res.RepoURL)
		}
	}
	return nil
}

func runClean(h *hive.Hive, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	fs.SetOutput(stderr)
	group := fs.String("group", "", "clean cached external skills in a group")
	all := fs.Bool("all", false, "clean all cached external skills under external/")
	if err := fs.Parse(reorderFlags(args, "all", "h", "help")); err != nil {
		return err
	}
	removed, err := h.Clean(hive.CleanConfig{
		Names: fs.Args(),
		Group: *group,
		All:   *all,
	})
	if err != nil {
		return err
	}
	if len(removed) == 0 {
		_, _ = fmt.Fprintln(stdout, "nothing to clean")
		return nil
	}
	for _, name := range removed {
		_, _ = fmt.Fprintf(stdout, "cleaned   %s\n", name)
	}
	return nil
}

func runUpdate(ctx context.Context, h *hive.Hive, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	group := fs.String("group", "", "update all external skills in a group")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	results, err := h.Update(ctx, hive.UpdateConfig{Names: fs.Args(), Group: *group})
	if err != nil {
		return err
	}
	if len(results) == 0 {
		_, _ = fmt.Fprintln(stdout, "no external skills to update")
		return nil
	}
	for _, res := range results {
		for _, s := range res.Skills {
			_, _ = fmt.Fprintf(stdout, "updated  %-24s <- %s (%s)\n", s.Name, res.RepoURL, s.Version)
		}
	}
	return nil
}

func runNew(h *hive.Hive, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	fs.SetOutput(stderr)
	desc := fs.String("desc", "", "skill description")
	version := fs.String("version", "0.1.0", "initial version")
	license := fs.String("license", "", "license identifier")
	group := fs.String("group", "", "optional group tag")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("usage: skill-hive new <name> [--desc \"...\"] [--version 0.1.0] [--group name]")
	}
	s, err := h.CreateCustom(hive.NewCustomConfig{
		Name:        fs.Arg(0),
		Description: *desc,
		Version:     *version,
		License:     *license,
		Group:       *group,
	})
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "created %s at %s/SKILL.md\n", s.Name, s.Path)
	return nil
}

func runDoctor(h *hive.Hive, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	verifyDisk := fs.Bool("verify-disk", false, "require every external skill in manifest to be installed on disk")
	if err := fs.Parse(reorderFlags(args, "verify-disk", "h", "help")); err != nil {
		return err
	}
	rep, err := h.Doctor(hive.DoctorConfig{VerifyDisk: *verifyDisk})
	if err != nil {
		return err
	}
	if !rep.ManifestPresent {
		_, _ = fmt.Fprintf(stdout, "warn: %s not found\n", hive.ManifestFileName)
	}
	for _, sr := range rep.Skills {
		status := "ok"
		if len(sr.Warnings) > 0 {
			status = strings.Join(sr.Warnings, "; ")
		}
		_, _ = fmt.Fprintf(stdout, "%-28s %-9s %s\n", sr.Skill.Name, sr.Skill.Kind, status)
	}
	for _, un := range rep.UnindexedPaths {
		_, _ = fmt.Fprintf(stdout, "unindexed directory on disk: %s\n", un)
	}
	if rep.HasErrors {
		return &exitCodeError{code: 2, msg: "doctor found issues"}
	}
	_, _ = fmt.Fprintf(stdout, "doctor: %d skill(s) healthy\n", len(rep.Skills))
	return nil
}

func runLink(ctx context.Context, h *hive.Hive, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("link", flag.ContinueOnError)
	fs.SetOutput(stderr)
	targetAgents := fs.Bool("agents", false, "link into ~/.agents/skills")
	targetClaude := fs.Bool("claude", false, "link into ~/.claude/skills")
	targetCodex := fs.Bool("codex", false, "link into ~/.codex/skills")
	customTarget := fs.String("target", "", "explicit target skills directory")
	group := fs.String("group", "", "link all skills in a group")
	force := fs.Bool("force", false, "replace existing symlinks or back up existing directories")
	uninstall := fs.Bool("uninstall", false, "remove symlinks pointing into this skill-hive")
	if err := fs.Parse(reorderFlags(args, "agents", "claude", "codex", "force", "uninstall", "h", "help")); err != nil {
		return err
	}

	names := fs.Args()
	if strings.TrimSpace(*group) != "" {
		grouped, err := h.List("", *group)
		if err != nil {
			return err
		}
		if len(grouped) == 0 {
			return fmt.Errorf("%w: no skills in group %q", hive.ErrSkillNotFound, *group)
		}
		for _, s := range grouped {
			names = append(names, s.Name)
		}
	}

	if !*uninstall {
		skillsToCheck, err := h.List(hive.KindExternal)
		if err != nil {
			return err
		}
		wanted := make(map[string]struct{}, len(names))
		for _, n := range names {
			wanted[n] = struct{}{}
		}
		var needInstall []string
		for _, s := range skillsToCheck {
			if len(wanted) > 0 {
				if _, ok := wanted[s.Name]; !ok {
					continue
				}
			}
			if !h.IsInstalled(s) {
				needInstall = append(needInstall, s.Name)
			}
		}
		if len(needInstall) > 0 {
			if _, err := h.Install(ctx, hive.InstallConfig{Names: needInstall}); err != nil {
				return err
			}
		}
	}

	home, _ := os.UserHomeDir()
	var targets []string
	if *targetAgents {
		targets = append(targets, filepath.Join(home, ".agents", "skills"))
	}
	if *targetClaude {
		targets = append(targets, filepath.Join(home, ".claude", "skills"))
	}
	if *targetCodex {
		targets = append(targets, filepath.Join(home, ".codex", "skills"))
	}
	if strings.TrimSpace(*customTarget) != "" {
		targets = append(targets, *customTarget)
	}
	if len(targets) == 0 {
		targets = []string{filepath.Join(home, ".agents", "skills")}
	}

	actions, err := h.Link(hive.LinkConfig{
		Targets:   targets,
		Names:     names,
		Force:     *force,
		Uninstall: *uninstall,
	})
	if err != nil {
		return err
	}
	for _, act := range actions {
		_, _ = fmt.Fprintf(stdout, "%-28s %-10s %s\n", act.Skill, act.Action, act.Target)
	}
	return nil
}

func runSync(ctx context.Context, h *hive.Hive, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	fs.SetOutput(stderr)
	remote := fs.String("remote", hive.DefaultRemoteURL, "git origin remote URL")
	branch := fs.String("branch", hive.DefaultBranch, "git branch to push")
	message := fs.String("m", "", "commit message")
	push := fs.Bool("push", false, "push branch to origin after committing")
	dryRun := fs.Bool("dry-run", false, "inspect remote and working tree status without mutating git state")
	if err := fs.Parse(reorderFlags(args, "push", "dry-run", "h", "help")); err != nil {
		return err
	}

	res, err := h.SyncRemote(ctx, hive.GitSyncConfig{
		RemoteURL: *remote,
		Branch:    *branch,
		Message:   *message,
		Push:      *push,
		DryRun:    *dryRun,
	})
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "remote=%s branch=%s committed=%t pushed=%t\n", res.RemoteURL, res.Branch, res.Committed, res.Pushed)
	if res.Status != "" && *dryRun {
		_, _ = fmt.Fprintf(stdout, "pending changes:\n%s\n", res.Status)
	}
	return nil
}
