package main

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"gopkg.in/yaml.v3"
)

type App struct {
	ctx context.Context

	mu       sync.Mutex
	cancel   context.CancelFunc
	config   Config
	settings Settings
	status   PatcherStatus
}

type Config struct {
	Version        string `json:"version"`
	ServerName     string `json:"serverName"`
	FileName       string `json:"fileName"`
	FileListURL    string `json:"fileListUrl"`
	PatcherURL     string `json:"patcherUrl"`
	StorageURL     string `json:"storageUrl"`
	ManifestSuffix string `json:"manifestSuffix"`
}

type Settings struct {
	ManifestURL string `json:"manifestUrl"`
	GameDir     string `json:"gameDir"`
}

type PatcherStatus struct {
	State         string `json:"state"`
	Message       string `json:"message"`
	Progress      int    `json:"progress"`
	ManifestURL   string `json:"manifestUrl"`
	GameDir       string `json:"gameDir"`
	Version       string `json:"version"`
	BuildVersion  string `json:"buildVersion"`
	ServerName    string `json:"serverName"`
	TotalFiles    int    `json:"totalFiles"`
	RequiredFiles int    `json:"requiredFiles"`
	DeleteFiles   int    `json:"deleteFiles"`
	DownloadBytes int64  `json:"downloadBytes"`
}

type patchManifest struct {
	Version        string      `yaml:"version" json:"version"`
	Deletes        []fileEntry `yaml:"deletes" json:"deletes"`
	DownloadPrefix string      `yaml:"downloadprefix" json:"downloadprefix"`
	Downloads      []fileEntry `yaml:"downloads" json:"downloads"`
	Unpacks        []fileEntry `yaml:"unpacks" json:"unpacks"`
}

type fileEntry struct {
	Name string `yaml:"name" json:"name"`
	MD5  string `yaml:"md5" json:"md5"`
	Date string `yaml:"date" json:"date"`
	Zip  string `yaml:"zip" json:"zip"`
	Size int64  `yaml:"size" json:"size"`
}

type patchPlan struct {
	Manifest patchManifest
	BaseURL  string
	Files    []fileEntry
	Deletes  []fileEntry
	Bytes    int64
}

func NewApp() *App {
	config := buildConfig()
	return &App{
		config: config,
		settings: Settings{
			ManifestURL: config.FileListURL,
		},
		status: PatcherStatus{
			State:        "idle",
			Message:      "Ready",
			ManifestURL:  config.FileListURL,
			BuildVersion: config.Version,
			ServerName:   config.ServerName,
		},
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.settings.GameDir = mustWorkingDir()
	a.status.GameDir = a.settings.GameDir
}

func (a *App) GetStatus() PatcherStatus {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.status.ManifestURL = a.settings.ManifestURL
	a.status.GameDir = a.settings.GameDir
	a.status.BuildVersion = a.config.Version
	a.status.ServerName = a.config.ServerName
	return a.status
}

func (a *App) SaveSettings(settings Settings) PatcherStatus {
	a.mu.Lock()
	defer a.mu.Unlock()

	settings.ManifestURL = strings.TrimSpace(settings.ManifestURL)
	settings.GameDir = strings.TrimSpace(settings.GameDir)
	if settings.ManifestURL == "" {
		settings.ManifestURL = a.config.FileListURL
	}
	if settings.GameDir == "" {
		settings.GameDir = mustWorkingDir()
	}

	a.settings = settings
	a.status.ManifestURL = settings.ManifestURL
	a.status.GameDir = settings.GameDir
	a.status.Message = "Settings updated"
	a.emitStatusLocked()
	return a.status
}

func (a *App) Check() error {
	return a.start("checking", func(ctx context.Context) error {
		plan, err := a.buildPlan(ctx)
		if err != nil {
			return err
		}

		msg := "Up to date"
		if len(plan.Files) > 0 || len(plan.Deletes) > 0 {
			msg = fmt.Sprintf("%d file(s) need updates, %d file(s) queued for delete", len(plan.Files), len(plan.Deletes))
		}

		a.setStatus(PatcherStatus{
			State:         "ready",
			Message:       msg,
			Progress:      100,
			Version:       plan.Manifest.Version,
			TotalFiles:    len(plan.Manifest.Downloads),
			RequiredFiles: len(plan.Files),
			DeleteFiles:   len(plan.Deletes),
			DownloadBytes: plan.Bytes,
		})
		a.log(msg)
		return nil
	})
}

func (a *App) Patch() error {
	return a.start("patching", func(ctx context.Context) error {
		plan, err := a.buildPlan(ctx)
		if err != nil {
			return err
		}
		if len(plan.Files) == 0 && len(plan.Deletes) == 0 {
			a.setProgress(100, "Already up to date")
			a.log("Already up to date.")
			return nil
		}

		start := time.Now()
		a.log(fmt.Sprintf("Patching from %s", plan.BaseURL))
		a.setProgress(0, "Patching")

		for _, entry := range plan.Deletes {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := a.deleteFile(entry); err != nil {
				a.log(err.Error())
				continue
			}
			a.log("Deleted " + entry.Name)
		}

		var completed int64
		totalBytes := plan.Bytes
		if totalBytes < 1 {
			totalBytes = 1
		}

		for _, entry := range plan.Files {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := a.downloadFile(ctx, plan.BaseURL, entry); err != nil {
				return err
			}
			completed += entry.normalizedSize()
			progress := int(completed * 100 / totalBytes)
			a.setProgress(progress, "Downloaded "+entry.Name)
			a.log(fmt.Sprintf("Patched %s (%s)", entry.Name, formatBytes(entry.normalizedSize())))
		}

		a.setProgress(100, fmt.Sprintf("Complete in %s", time.Since(start).Round(time.Millisecond)))
		a.log("Patch complete.")
		return nil
	})
}

func (a *App) Cancel() {
	a.mu.Lock()
	cancel := a.cancel
	a.mu.Unlock()

	if cancel != nil {
		cancel()
	}
}

func (a *App) Play() {
	a.log("Play target is not configured yet.")
}

func (a *App) start(state string, work func(context.Context) error) error {
	a.mu.Lock()
	if a.cancel != nil {
		a.mu.Unlock()
		return errors.New("patcher is already running")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.status.State = state
	a.status.Message = strings.Title(state)
	a.emitStatusLocked()
	a.mu.Unlock()

	go func() {
		err := work(ctx)

		a.mu.Lock()
		a.cancel = nil
		if err != nil {
			if errors.Is(err, context.Canceled) {
				a.status.State = "cancelled"
				a.status.Message = "Cancelled"
			} else {
				a.status.State = "error"
				a.status.Message = err.Error()
			}
		} else if a.status.State != "ready" {
			a.status.State = "idle"
		}
		a.emitStatusLocked()
		a.mu.Unlock()

		if err != nil {
			a.log(err.Error())
		}
	}()

	return nil
}

func (a *App) buildPlan(ctx context.Context) (patchPlan, error) {
	settings := a.currentSettings()
	manifest, baseURL, err := a.fetchManifest(ctx, settings.ManifestURL)
	if err != nil {
		return patchPlan{}, err
	}
	if manifest.DownloadPrefix != "" {
		baseURL = ensureTrailingSlash(manifest.DownloadPrefix)
	}

	plan := patchPlan{
		Manifest: manifest,
		BaseURL:  baseURL,
	}
	for _, entry := range manifest.Downloads {
		if err := ctx.Err(); err != nil {
			return patchPlan{}, err
		}
		needsUpdate, err := a.needsUpdate(entry)
		if err != nil {
			a.log(err.Error())
			continue
		}
		if needsUpdate {
			plan.Files = append(plan.Files, entry)
			plan.Bytes += entry.normalizedSize()
		}
	}
	for _, entry := range manifest.Deletes {
		path, err := a.safePath(entry.Name)
		if err != nil {
			a.log(err.Error())
			continue
		}
		if _, err := os.Stat(path); err == nil {
			plan.Deletes = append(plan.Deletes, entry)
		}
	}

	a.setPlanStatus("Manifest loaded", manifest.Version, len(manifest.Downloads), len(plan.Files), len(plan.Deletes), plan.Bytes)
	return plan, nil
}

func (a *App) fetchManifest(ctx context.Context, manifestURL string) (patchManifest, string, error) {
	var lastErr error
	for _, resolved := range a.manifestCandidates(manifestURL) {
		manifest, err := fetchManifestFile(ctx, resolved)
		if err == nil {
			return manifest, baseURL(resolved), nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("no manifest URL candidates")
	}
	return patchManifest{}, "", lastErr
}

func fetchManifestFile(ctx context.Context, resolved string) (patchManifest, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resolved, nil)
	if err != nil {
		return patchManifest{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return patchManifest{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return patchManifest{}, fmt.Errorf("manifest request failed for %s: %s", resolved, resp.Status)
	}

	var manifest patchManifest
	if err := yaml.NewDecoder(resp.Body).Decode(&manifest); err != nil {
		return patchManifest{}, err
	}
	return manifest, nil
}

func (a *App) needsUpdate(entry fileEntry) (bool, error) {
	path, err := a.safePath(entry.Name)
	if err != nil {
		return false, err
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return true, nil
		}
		return false, err
	}
	if entry.MD5 == "" {
		return false, nil
	}

	sum, err := fileMD5(path)
	if err != nil {
		return false, err
	}
	return !strings.EqualFold(sum, entry.MD5), nil
}

func (a *App) downloadFile(ctx context.Context, base string, entry fileEntry) error {
	target, err := a.safePath(entry.Name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}

	fileURL, err := url.JoinPath(base, strings.ReplaceAll(entry.Name, "\\", "/"))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("download failed for %s: %s", entry.Name, resp.Status)
	}

	temp := target + ".patching"
	out, err := os.Create(temp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, resp.Body); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if entry.MD5 != "" {
		sum, err := fileMD5(temp)
		if err != nil {
			return err
		}
		if !strings.EqualFold(sum, entry.MD5) {
			_ = os.Remove(temp)
			return fmt.Errorf("md5 mismatch for %s", entry.Name)
		}
	}
	return os.Rename(temp, target)
}

func (a *App) deleteFile(entry fileEntry) error {
	path, err := a.safePath(entry.Name)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("failed deleting %s: %w", entry.Name, err)
	}
	return nil
}

func (a *App) safePath(name string) (string, error) {
	settings := a.currentSettings()
	cleanName := filepath.Clean(strings.ReplaceAll(name, "/", string(os.PathSeparator)))
	if filepath.IsAbs(cleanName) || cleanName == "." || strings.HasPrefix(cleanName, ".."+string(os.PathSeparator)) || cleanName == ".." {
		return "", fmt.Errorf("unsafe manifest path skipped: %s", name)
	}

	root, err := filepath.Abs(settings.GameDir)
	if err != nil {
		return "", err
	}
	path, err := filepath.Abs(filepath.Join(root, cleanName))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", fmt.Errorf("unsafe manifest path skipped: %s", name)
	}
	return path, nil
}

func (a *App) currentSettings() Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings
}

func (a *App) setProgress(progress int, message string) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.status.Progress = progress
	a.status.Message = message
	a.emitStatusLocked()
}

func (a *App) setPlanStatus(message string, version string, totalFiles int, requiredFiles int, deleteFiles int, downloadBytes int64) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.status.Message = message
	a.status.Version = version
	a.status.TotalFiles = totalFiles
	a.status.RequiredFiles = requiredFiles
	a.status.DeleteFiles = deleteFiles
	a.status.DownloadBytes = downloadBytes
	a.status.ManifestURL = a.settings.ManifestURL
	a.status.GameDir = a.settings.GameDir
	a.emitStatusLocked()
}

func (a *App) setStatus(next PatcherStatus) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if next.State != "" {
		a.status.State = next.State
	}
	if next.Message != "" {
		a.status.Message = next.Message
	}
	a.status.Progress = next.Progress
	a.status.Version = next.Version
	a.status.TotalFiles = next.TotalFiles
	a.status.RequiredFiles = next.RequiredFiles
	a.status.DeleteFiles = next.DeleteFiles
	a.status.DownloadBytes = next.DownloadBytes
	a.status.ManifestURL = a.settings.ManifestURL
	a.status.GameDir = a.settings.GameDir
	a.emitStatusLocked()
}

func (a *App) emitStatusLocked() {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "patch:status", a.status)
	}
}

func (a *App) log(message string) {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "patch:log", time.Now().Format("15:04:05")+"  "+message)
	}
}

func fileMD5(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	hash := md5.New()
	if _, err := io.Copy(hash, f); err != nil {
		return "", err
	}
	return strings.ToUpper(hex.EncodeToString(hash.Sum(nil))), nil
}

func (a *App) manifestCandidates(raw string) []string {
	raw = strings.TrimSpace(raw)
	if strings.HasSuffix(strings.ToLower(raw), ".yml") || strings.HasSuffix(strings.ToLower(raw), ".yaml") {
		return []string{raw}
	}

	base := ensureTrailingSlash(raw)
	suffix := a.config.ManifestSuffix
	return []string{
		base + suffix + "/filelist_" + suffix + ".yml",
		base + "filelist_" + suffix + ".yml",
		base + "filelist.yml",
	}
}

func baseURL(raw string) string {
	i := strings.LastIndex(raw, "/")
	if i == -1 {
		return ensureTrailingSlash(raw)
	}
	return raw[:i+1]
}

func ensureTrailingSlash(raw string) string {
	if strings.HasSuffix(raw, "/") {
		return raw
	}
	return raw + "/"
}

func mustWorkingDir() string {
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	return wd
}

func formatBytes(size int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	value := float64(size)
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d %s", size, units[unit])
	}
	return fmt.Sprintf("%.2f %s", value, units[unit])
}

func (entry fileEntry) normalizedSize() int64 {
	if entry.Size < 1 {
		return 1
	}
	return entry.Size
}
