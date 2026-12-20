package runner

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Dependency targets for `versetool deps` / the REPL `/deps` command.
const (
	DepsAll    = "all"
	DepsGo     = "go"
	DepsDotNet = "dotnet"
)

// NormalizeDepsTarget resolves a user token to a canonical deps target.
func NormalizeDepsTarget(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", DepsAll:
		return DepsAll, true
	case DepsGo, "golang":
		return DepsGo, true
	case DepsDotNet, ".net", "net":
		return DepsDotNet, true
	}
	return "", false
}

// ParseDepsArgs parses "[install|verify] [go|dotnet|all]" in any order.
// Defaults are action=install, target=all.
func ParseDepsArgs(args []string) (action, target string, ok bool) {
	action, target = "install", DepsAll
	rest := args
	for len(rest) > 0 {
		token := strings.ToLower(strings.TrimSpace(rest[0]))
		switch token {
		case "install", "verify":
			action = token
		default:
			t, valid := NormalizeDepsTarget(token)
			if !valid || token == "" {
				return "", "", false
			}
			target = t
		}
		rest = rest[1:]
	}
	return action, target, true
}

func requireTool(name string) error {
	if _, err := exec.LookPath(name); err != nil {
		return fmt.Errorf("%s not found in PATH (install the toolchain first; `versetool doctor` shows what is missing)", name)
	}
	return nil
}

// InstallGoDependencies downloads the Go module requirements of Verse.Engine
// and Verse.Cli into the local module cache. It respects go.mod/go.sum and
// never edits them.
func (r *Runner) InstallGoDependencies() error {
	if err := requireTool("go"); err != nil {
		return err
	}
	for _, dir := range []string{
		filepath.Join(r.cfg.ProjectRoot, "core", "src", "Verse.Engine"),
		filepath.Join(r.cfg.ProjectRoot, "core", "src", "Verse.Cli"),
	} {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
			return fmt.Errorf("go.mod missing: %s", dir)
		}
		if err := streamCmd(dir, "go", "mod", "download"); err != nil {
			return fmt.Errorf("go mod download (%s): %w", dir, err)
		}
	}
	return nil
}

// InstallDotNetDependencies restores the full Verse solution (all projects,
// including Verse.Tests) so builds and tests work offline afterwards.
func (r *Runner) InstallDotNetDependencies() error {
	if err := requireTool("dotnet"); err != nil {
		return err
	}
	srcDir := filepath.Join(r.cfg.ProjectRoot, "core", "src")
	if _, err := os.Stat(filepath.Join(srcDir, "Verse.slnx")); err != nil {
		return fmt.Errorf("Verse.slnx missing under %s", srcDir)
	}
	if err := streamCmd(srcDir, "dotnet", "restore", "Verse.slnx", "--nologo"); err != nil {
		return fmt.Errorf("dotnet restore Verse.slnx: %w", err)
	}
	return nil
}

// VerifyGoDependencies checks the downloaded Go module cache against go.sum.
func (r *Runner) VerifyGoDependencies() error {
	if err := requireTool("go"); err != nil {
		return err
	}
	for _, dir := range []string{
		filepath.Join(r.cfg.ProjectRoot, "core", "src", "Verse.Engine"),
		filepath.Join(r.cfg.ProjectRoot, "core", "src", "Verse.Cli"),
	} {
		if err := streamCmd(dir, "go", "mod", "verify"); err != nil {
			return fmt.Errorf("go mod verify (%s): %w", dir, err)
		}
	}
	return nil
}

// VerifyDotNetDependencies reports whether a restore has produced the Api
// project's assets file. (There is no `dotnet restore --verify` equivalent;
// run install to (re)create it.)
func (r *Runner) VerifyDotNetDependencies() error {
	assets := filepath.Join(r.cfg.ProjectRoot, "core", "src", "Verse.Api", "obj", "project.assets.json")
	if _, err := os.Stat(assets); err != nil {
		return fmt.Errorf("dotnet restore not found (%s) — run `versetool deps install dotnet`", assets)
	}
	return nil
}

// installDeps runs the selected steps in order and stops at the first failure.
func installDeps(target string, goFn, dotnetFn func() error) error {
	switch target {
	case DepsGo:
		return goFn()
	case DepsDotNet:
		return dotnetFn()
	default: // all: Go first (fast, fails early), then .NET (slow, network-heavy)
		if err := goFn(); err != nil {
			return err
		}
		return dotnetFn()
	}
}

// InstallDependencies downloads Go and/or .NET dependencies for target.
func (r *Runner) InstallDependencies(target string) error {
	return installDeps(target, r.InstallGoDependencies, r.InstallDotNetDependencies)
}

// VerifyDependencies verifies Go and/or .NET dependencies for target.
func (r *Runner) VerifyDependencies(target string) error {
	return installDeps(target, r.VerifyGoDependencies, r.VerifyDotNetDependencies)
}
