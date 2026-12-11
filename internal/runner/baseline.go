package runner

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

type BaselineStore struct {
	UpdatedAt      string                  `json:"updated_at"`
	EnvFingerprint string                  `json:"env_fingerprint,omitempty"`
	Metrics        map[string]BaselineItem `json:"metrics"`
}

type BaselineItem struct {
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
}

func LoadBaseline(cwd string) (*BaselineStore, error) {
	path := filepath.Join(cwd, ".nut", "baseline.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var store BaselineStore
	if err := json.Unmarshal(data, &store); err != nil {
		return nil, err
	}
	return &store, nil
}

func LoadComparisonBaseline(cwd, against string) (*BaselineStore, error) {
	if against == "" || against == "baseline" {
		return LoadBaseline(cwd)
	}
	if strings.HasPrefix(against, "run:") {
		runID := strings.TrimPrefix(against, "run:")
		rec, err := LoadRunRecord(cwd, runID)
		if err != nil {
			return nil, err
		}
		store := &BaselineStore{
			UpdatedAt: rec.Timestamp,
			Metrics:   make(map[string]BaselineItem, len(rec.Metrics)),
		}
		if rec.Provenance != nil {
			store.EnvFingerprint = rec.Provenance.EnvFingerprint
		}
		for _, m := range rec.Metrics {
			if m.Status == ir.StatusPass {
				store.Metrics[m.Name] = BaselineItem{Value: m.Value, Unit: m.Unit}
			}
		}
		return store, nil
	}
	if strings.HasPrefix(against, "git:") {
		ref := strings.TrimPrefix(against, "git:")
		cmd := exec.Command("git", "show", ref+":.nut/baseline.json")
		cmd.Dir = cwd
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("failed to read .nut/baseline.json at git ref %q: %w", ref, err)
		}
		var store BaselineStore
		if err := json.Unmarshal(out, &store); err != nil {
			return nil, err
		}
		return &store, nil
	}
	return nil, fmt.Errorf("invalid baseline selector %q (use baseline, run:<id>, or git:<ref>)", against)
}

func SaveBaseline(cwd string, metrics []ir.MetricSample, partial bool) error {
	if len(metrics) == 0 {
		return fmt.Errorf("no measurements to save")
	}
	current := make(map[string]BaselineItem, len(metrics))
	for _, m := range metrics {
		if m.Status != ir.StatusPass {
			return fmt.Errorf("measurement %q did not pass (%s)", m.Name, m.Status)
		}
		if _, exists := current[m.Name]; exists {
			return fmt.Errorf("multiple measurements produced metric %q", m.Name)
		}
		current[m.Name] = BaselineItem{Value: m.Value, Unit: m.Unit}
	}
	dir := filepath.Join(cwd, ".nut")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	store := BaselineStore{
		UpdatedAt:      time.Now().UTC().Format(time.RFC3339),
		EnvFingerprint: ComputeEnvFingerprint(),
		Metrics:        make(map[string]BaselineItem, len(metrics)),
	}
	if partial {
		prev, err := LoadBaseline(cwd)
		if err != nil {
			return err
		}
		if prev != nil {
			if prev.EnvFingerprint != "" && prev.EnvFingerprint != store.EnvFingerprint {
				return fmt.Errorf("baseline environment differs; run a full benchmark to replace it")
			}
			maps.Copy(store.Metrics, prev.Metrics)
		}
	}
	maps.Copy(store.Metrics, current)
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "baseline.json"), append(data, '\n'), 0o644)
}
