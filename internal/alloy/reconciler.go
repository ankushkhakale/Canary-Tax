package alloy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/template"
	"time"
)

type Reconciler struct {
	TemplatePath string
	ConfigPath   string
	AlloyURL     string
	HTTPClient   *http.Client
	Logger       *slog.Logger
}

func NewReconciler(templatePath, configPath, alloyURL string, logger *slog.Logger) *Reconciler {
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stdout, nil))
	}
	return &Reconciler{
		TemplatePath: templatePath,
		ConfigPath:   configPath,
		AlloyURL:     strings.TrimRight(alloyURL, "/"),
		HTTPClient:   &http.Client{Timeout: 20 * time.Second},
		Logger:       logger,
	}
}

type templateData struct {
	DropRegex     string
	DropDebugLogs bool
}

func BuildDropRegex(labels []string) string {
	if len(labels) == 0 {
		return ""
	}
	cp := append([]string(nil), labels...)
	sort.Strings(cp)
	return "^(" + strings.Join(cp, "|") + ")$"
}

func (r *Reconciler) Render(dropLabels []string) ([]byte, error) {
	tmpl, err := template.ParseFiles(r.TemplatePath)
	if err != nil {
		return nil, fmt.Errorf("parse alloy template %s: %w", r.TemplatePath, err)
	}
	var buf bytes.Buffer
	data := templateData{
		DropRegex:     BuildDropRegex(dropLabels),
		DropDebugLogs: len(dropLabels) > 0,
	}
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("execute alloy template: %w", err)
	}
	return buf.Bytes(), nil
}

func (r *Reconciler) Reconcile(ctx context.Context, dropLabels []string) (bool, error) {
	rendered, err := r.Render(dropLabels)
	if err != nil {
		return false, err
	}

	existing, readErr := os.ReadFile(r.ConfigPath)
	if readErr == nil && bytes.Equal(existing, rendered) {
		return false, nil
	}

	bakPath := r.ConfigPath + ".bak"
	hasBackup := false
	if readErr == nil {
		if err := writeAtomic(bakPath, existing); err != nil {
			return false, fmt.Errorf("write backup %s: %w", bakPath, err)
		}
		hasBackup = true
	}

	if err := writeAtomic(r.ConfigPath, rendered); err != nil {
		return false, fmt.Errorf("write config %s: %w", r.ConfigPath, err)
	}

	if err := r.reload(ctx); err != nil {
		r.Logger.Error("alloy reload failed, rolling back", slog.String("error", err.Error()))
		if hasBackup {
			if rbErr := writeAtomic(r.ConfigPath, existing); rbErr != nil {
				return false, fmt.Errorf("reload failed (%w) and rollback write failed: %v", err, rbErr)
			}
			if rbReloadErr := r.reload(ctx); rbReloadErr != nil {
				return false, fmt.Errorf("reload failed (%w) and rollback reload failed: %v", err, rbReloadErr)
			}
		}
		return false, fmt.Errorf("alloy reload rejected (rolled back): %w", err)
	}

	return true, nil
}

func (r *Reconciler) reload(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.AlloyURL+"/-/reload", nil)
	if err != nil {
		return fmt.Errorf("build reload request: %w", err)
	}
	resp, err := r.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("post /-/reload: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func writeAtomic(target string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(target), err)
	}
	tmp := target + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("open tmp %s: %w", tmp, err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("write tmp %s: %w", tmp, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("sync tmp %s: %w", tmp, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close tmp %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, target); err != nil {
		return fmt.Errorf("rename %s -> %s: %w", tmp, target, err)
	}
	return nil
}
