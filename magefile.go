//go:build mage

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const defaultFileName = "patcher"

var (
	binDir      = "bin"
	wailsBinDir = filepath.Join("build", "bin")
)

// Build compiles the Wails app into bin.
func Build() error {
	if err := runWails("build", "-clean", "-o", executableName(buildFileName()), "-ldflags", buildLDFlags()); err != nil {
		return err
	}

	return copyBuiltExecutable()
}

// Run runs the existing binary with bin as the working directory.
func Run() error {
	absBinDir, err := filepath.Abs(binDir)
	if err != nil {
		return err
	}

	return run(absBinDir, filepath.Join(absBinDir, executableName(buildFileName())))
}

// Runtest starts an attached Wails development run with debug logging.
func Runtest() error {
	return runWails("dev", "-loglevel", "Debug")
}

func executableName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}

	return name
}

func copyBuiltExecutable() error {
	if err := os.MkdirAll(binDir, 0755); err != nil {
		return err
	}

	name := executableName(buildFileName())
	src := filepath.Join(wailsBinDir, name)
	dst := filepath.Join(binDir, name)

	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}

	return out.Close()
}

func runWails(args ...string) error {
	pnpmDir, err := findPnpmDir()
	if err != nil {
		return err
	}

	return runWithEnv(".", []string{pathEnvWith(pnpmDir)}, "wails", args...)
}

func buildFileName() string {
	return envDefault("FILE_NAME", defaultFileName)
}

func buildLDFlags() string {
	values := map[string]string{
		"main.buildVersion":   envDefault("VERSION", "dev"),
		"main.serverName":     envDefault("SERVER_NAME", "Patcher"),
		"main.fileName":       buildFileName(),
		"main.fileListURL":    envDefault("FILELIST_URL", "https://github.com/xackery/eqemupatcher/releases/latest/download"),
		"main.patcherURL":     os.Getenv("PATCHER_URL"),
		"main.storageURL":     os.Getenv("STORAGE_URL"),
		"main.manifestSuffix": envDefault("MANIFEST_SUFFIX", "rof"),
	}

	parts := make([]string, 0, len(values))
	for key, value := range values {
		parts = append(parts, "-X", key+"="+value)
	}
	return quoteLDFlags(parts)
}

func quoteLDFlags(parts []string) string {
	quoted := make([]string, 0, len(parts))
	for _, part := range parts {
		quoted = append(quoted, quoteLDFlagPart(part))
	}
	return strings.Join(quoted, " ")
}

func quoteLDFlagPart(part string) string {
	if !strings.ContainsAny(part, " \t'\"") {
		return part
	}
	return "'" + strings.ReplaceAll(part, "'", `'\''`) + "'"
}

func envDefault(name string, fallback string) string {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	return value
}

func findPnpmDir() (string, error) {
	for _, name := range []string{"pnpm", "pnpm.cmd"} {
		path, err := exec.LookPath(name)
		if err == nil {
			return filepath.Dir(path), nil
		}
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	candidates := []string{
		filepath.Join(home, ".cache", "codex-runtimes", "codex-primary-runtime", "dependencies", "bin"),
		filepath.Join(home, "AppData", "Local", "pnpm"),
	}

	for _, dir := range candidates {
		if exists(filepath.Join(dir, "pnpm.cmd")) || exists(filepath.Join(dir, "pnpm.exe")) {
			return dir, nil
		}
	}

	return "", fmt.Errorf("pnpm was not found; install pnpm or add it to PATH")
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func pathEnvWith(dir string) string {
	key := "PATH"
	if runtime.GOOS == "windows" {
		key = "Path"
	}

	return key + "=" + dir + string(os.PathListSeparator) + os.Getenv(key)
}

func run(dir string, name string, args ...string) error {
	return runWithEnv(dir, nil, name, args...)
}

func runWithEnv(dir string, env []string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %v: %w", name, args, err)
	}

	return nil
}
