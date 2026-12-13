package runner

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

type historyMetric struct {
	Name   string    `json:"name"`
	Value  float64   `json:"value"`
	Unit   string    `json:"unit,omitempty"`
	Status ir.Status `json:"status"`
}

type hashCall struct {
	wg  sync.WaitGroup
	sum [32]byte
	ok  bool
}

type runHashCache struct {
	cwd       string
	mu        sync.Mutex
	hashes    map[string][32]byte
	inflight  map[string]*hashCall
	cfgOnce   sync.Once
	importCfg []string
}

const (
	MaxRunRecords   = 30
	MaxCacheEntries = 200
	MaxHistoryLines = 200
)

func ComputeEnvFingerprint() string {
	return fmt.Sprintf("%s/%s/cpu%d/%s", runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), runtime.Version())
}

func CurrentGitCommit(cwd string) string {
	cmd := exec.Command("git", "rev-parse", "--short", "HEAD")
	cmd.Dir = cwd
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func ComputeSpecHash(spec ir.NutSpec) string {
	h := sha256.New()
	for _, b := range spec.Blocks {
		writeHashString(h, string(b.Category))
		writeHashString(h, b.Name)
		writeHashString(h, b.Target)
		writeHashString(h, b.Body)
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

func ComputePureCacheKey(cwd string, block ir.RawBlock, eng string, files []string) string {
	return computePureCacheKeyWithRunCache(nil, cwd, block, eng, files, nil)
}

func LoadCachedCheck(cwd, key string) (*ir.CheckResult, bool) {
	if key == "" {
		return nil, false
	}
	path := filepath.Join(cwd, ".nut", "cache", key+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var res ir.CheckResult
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, false
	}
	res.Cached = true
	return &res, true
}

func SaveCachedCheck(cwd, key string, res ir.CheckResult) {
	dir := filepath.Join(cwd, ".nut", "cache")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	data, err := json.Marshal(res)
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, key+".json"), data, 0o644)
	pruneCacheEntries(dir, MaxCacheEntries)
}

func BuildProvenance(cwd string, spec ir.NutSpec, command, seed string) *ir.ProvenanceRecord {
	ts := time.Now().UTC()
	var rnd [2]byte
	_, _ = rand.Read(rnd[:])
	runID := fmt.Sprintf("run-%s-%s", ts.Format("20060102-150405"), hex.EncodeToString(rnd[:]))
	return &ir.ProvenanceRecord{
		RunID:          runID,
		Timestamp:      ts.Format(time.RFC3339),
		GitCommit:      CurrentGitCommit(cwd),
		SpecHash:       ComputeSpecHash(spec),
		EnvFingerprint: ComputeEnvFingerprint(),
		Seed:           seed,
		Command:        command,
	}
}

func SaveRunRecord(cwd string, report ir.RunReport) error {
	if report.RunID == "" {
		return nil
	}
	dir := filepath.Join(cwd, ".nut", "runs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(report)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, report.RunID+".json"), append(data, '\n'), 0o644); err != nil {
		return err
	}
	pruneRunRecords(dir, MaxRunRecords)
	return nil
}

func ListRunRecords(cwd string, limit int) ([]ir.RunReport, error) {
	dir := filepath.Join(cwd, ".nut", "runs")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	if limit > 0 && len(names) > limit {
		names = names[:limit]
	}
	out := make([]ir.RunReport, 0, len(names))
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		var report ir.RunReport
		if err := json.Unmarshal(data, &report); err == nil {
			out = append(out, report)
		}
	}
	return out, nil
}

func LoadRunRecord(cwd, runID string) (*ir.RunReport, error) {
	if strings.EqualFold(strings.TrimSpace(runID), "latest") {
		recs, err := ListRunRecords(cwd, 1)
		if err != nil {
			return nil, err
		}
		if len(recs) == 0 {
			return nil, fmt.Errorf("no run records found in .nut/runs/")
		}
		return &recs[0], nil
	}
	path := filepath.Join(cwd, ".nut", "runs", runID+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var report ir.RunReport
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, err
	}
	return &report, nil
}

func AppendHistory(cwd string, metrics []ir.MetricSample) error {
	if len(metrics) == 0 {
		return nil
	}
	dir := filepath.Join(cwd, ".nut")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	compact := make([]historyMetric, 0, len(metrics))
	for _, m := range metrics {
		compact = append(compact, historyMetric{
			Name:   m.Name,
			Value:  m.Value,
			Unit:   m.Unit,
			Status: m.Status,
		})
	}
	entry := map[string]any{
		"timestamp":       time.Now().UTC().Format(time.RFC3339),
		"env_fingerprint": ComputeEnvFingerprint(),
		"metrics":         compact,
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "history.jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(append(line, '\n'))
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	trimHistoryFile(path, MaxHistoryLines)
	return nil
}

func newRunHashCache(cwd string) *runHashCache {
	return &runHashCache{cwd: cwd}
}

func (rc *runHashCache) fileSHA256(rel string) ([32]byte, bool) {
	rc.mu.Lock()
	if rc.hashes != nil {
		if sum, ok := rc.hashes[rel]; ok {
			rc.mu.Unlock()
			return sum, true
		}
	}
	if rc.inflight != nil {
		if call, ok := rc.inflight[rel]; ok {
			rc.mu.Unlock()
			call.wg.Wait()
			return call.sum, call.ok
		}
	} else {
		rc.inflight = make(map[string]*hashCall, 16)
	}
	call := &hashCall{}
	call.wg.Add(1)
	rc.inflight[rel] = call
	rc.mu.Unlock()

	data, err := os.ReadFile(filepath.Join(rc.cwd, rel))
	if err == nil {
		call.sum = sha256.Sum256(data)
		call.ok = true
	}

	rc.mu.Lock()
	delete(rc.inflight, rel)
	if call.ok {
		if rc.hashes == nil {
			rc.hashes = make(map[string][32]byte, 32)
		}
		rc.hashes[rel] = call.sum
	}
	rc.mu.Unlock()
	call.wg.Done()
	return call.sum, call.ok
}

func (rc *runHashCache) importConfigs() []string {
	rc.cfgOnce.Do(func() {
		for _, cfg := range []string{"tsconfig.json", "jsconfig.json", "go.mod"} {
			if _, err := os.Stat(filepath.Join(rc.cwd, cfg)); err == nil {
				rc.importCfg = append(rc.importCfg, cfg)
			}
		}
	})
	return rc.importCfg
}

func computePureCacheKeyWithRunCache(rc *runHashCache, cwd string, block ir.RawBlock, eng string, files []string, importSyntaxes map[string]ir.RawBlock) string {
	h := sha256.New()
	writeHashString(h, ir.ResolvedVersion())
	writeHashString(h, eng)
	hashRawBlockForCache(h, block)

	extraCount := 0
	var schema string
	if eng == "builtin:structured" {
		schema = block.Field("schema")
		if schema != "" {
			extraCount++
		}
	}
	var cfgs []string
	if eng == "builtin:imports" {
		if block.Field("root") != "" || block.Field("entrypoint") != "" || block.Field("forbid-internal-import") != "" {
			return ""
		}
		names := make([]string, 0, len(importSyntaxes))
		for name, sb := range importSyntaxes {
			if sb.Field("run") != "" || sb.Field("cmd") != "" || sb.Field("command") != "" {
				return ""
			}
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			hashRawBlockForCache(h, importSyntaxes[name])
		}
		if rc != nil {
			cfgs = rc.importConfigs()
		} else {
			for _, cfg := range []string{"tsconfig.json", "jsconfig.json", "go.mod"} {
				if _, err := os.Stat(filepath.Join(cwd, cfg)); err == nil {
					cfgs = append(cfgs, cfg)
				}
			}
		}
		extraCount += len(cfgs)
	}

	inputs := files
	if extraCount > 0 || !sort.StringsAreSorted(files) {
		inputs = make([]string, 0, len(files)+extraCount)
		inputs = append(inputs, files...)
		if schema != "" {
			inputs = append(inputs, schema)
		}
		inputs = append(inputs, cfgs...)
		sort.Strings(inputs)
	}

	var sumBuf [32]byte
	for _, rel := range inputs {
		if rc != nil {
			var ok bool
			sumBuf, ok = rc.fileSHA256(rel)
			if !ok {
				return ""
			}
		} else {
			data, err := os.ReadFile(filepath.Join(cwd, rel))
			if err != nil {
				return ""
			}
			sumBuf = sha256.Sum256(data)
		}
		writeHashString(h, rel)
		_, _ = h.Write(sumBuf[:])
	}
	var final [32]byte
	h.Sum(final[:0])
	return hex.EncodeToString(final[:12])
}

func hashRawBlockForCache(h hash.Hash, b ir.RawBlock) {
	writeHashString(h, string(b.Category))
	writeHashString(h, b.Keyword)
	writeHashString(h, b.Name)
	writeHashString(h, b.Target)
	writeHashString(h, b.Extends)
	writeHashString(h, b.Via)
	writeHashString(h, b.OutputPath)
	writeHashString(h, b.ExampleExpect)
	writeHashString(h, b.ExampleTarget)
	writeHashString(h, b.Body)
	for _, fl := range b.Flags {
		writeHashString(h, fl)
	}
	_, _ = h.Write([]byte{0xff})
	for _, ln := range b.Lines {
		writeHashString(h, ln)
	}
	_, _ = h.Write([]byte{0xff})
	if len(b.Fields) > 0 {
		keys := make([]string, 0, len(b.Fields))
		for k := range b.Fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			writeHashString(h, k)
			for _, v := range b.Fields[k] {
				writeHashString(h, v)
			}
			_, _ = h.Write([]byte{0xfe})
		}
	}
}

func writeHashString(h hash.Hash, s string) {
	_, _ = h.Write([]byte(s))
	_, _ = h.Write([]byte{0})
}

func pruneRunRecords(dir string, limit int) {
	if limit <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	if len(names) <= limit {
		return
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for _, old := range names[limit:] {
		_ = os.Remove(filepath.Join(dir, old))
	}
}

func pruneCacheEntries(dir string, limit int) {
	if limit <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		name    string
		modTime time.Time
	}
	var items []item
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, item{name: e.Name(), modTime: info.ModTime()})
	}
	if len(items) <= limit {
		return
	}
	sort.Slice(items, func(i, j int) bool {
		if !items[i].modTime.Equal(items[j].modTime) {
			return items[i].modTime.After(items[j].modTime)
		}
		return items[i].name > items[j].name
	})
	for _, old := range items[limit:] {
		_ = os.Remove(filepath.Join(dir, old.name))
	}
}

func trimHistoryFile(path string, limit int) {
	if limit <= 0 {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	rawLines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(rawLines) <= limit {
		return
	}
	trimmed := strings.Join(rawLines[len(rawLines)-limit:], "\n") + "\n"
	_ = os.WriteFile(path, []byte(trimmed), 0o644)
}
