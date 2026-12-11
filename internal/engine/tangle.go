package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

func RunEnforceBlock(cwd string, block ir.RawBlock, mode string) ir.CheckResult {
	start := time.Now()
	guarantee := ir.GuaranteeLevel(block.Field("guarantee"))
	if guarantee == "" {
		guarantee = ir.GuaranteeType
	}

	if block.OutputPath == "" {
		return enforceErr(block, guarantee, start, "Missing output path (use `-> path/to/file` or `to: path/to/file`).")
	}

	if strings.EqualFold(block.Field("mode"), "dir") {
		return runDirEnforce(cwd, block, mode, guarantee, start)
	}

	var expected string
	genCmd := block.Field("command")
	if genCmd == "" {
		genCmd = block.Field("run")
	}
	if genCmd != "" {
		out, err := runGeneratorCmd(cwd, block, genCmd)
		if err != nil {
			return enforceErr(block, guarantee, start, fmt.Sprintf("Generator command failed: %v", err))
		}
		expected = out
	} else {
		expected = block.Body
		if !strings.HasSuffix(expected, "\n") {
			expected += "\n"
		}
	}

	fullPath := filepath.Join(cwd, block.OutputPath)
	perm := parseFileMode(block.Field("chmod"))
	marker := block.Field("marker")

	if marker != "" {
		existingBytes, err := os.ReadFile(fullPath)
		if err != nil {
			return ir.CheckResult{
				Name:      block.Name,
				Category:  block.Category,
				Status:    ir.StatusFail,
				Guarantee: guarantee,
				Summary:   fmt.Sprintf("Target file for marker %q not found: %s", marker, block.OutputPath),
				Narrative: block.Location.Narrative,
				Location:  block.Location,
				Evidence:  ir.Evidence{Engine: "builtin:tangle", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
			}
		}
		existing := string(existingBytes)
		sIdx, eIdx, ok := findMarkerRange(existing, marker)
		if !ok {
			return enforceErr(block, guarantee, start, fmt.Sprintf("Marker %q not found in %s", marker, block.OutputPath))
		}
		if mode == "tangle" {
			updated := existing[:sIdx] + expected + existing[eIdx:]
			if err := os.WriteFile(fullPath, []byte(updated), perm); err != nil {
				return enforceErr(block, guarantee, start, err.Error())
			}
			return ir.CheckResult{
				Name:      block.Name,
				Category:  block.Category,
				Status:    ir.StatusPass,
				Guarantee: guarantee,
				Summary:   fmt.Sprintf("Tangled marker %q -> %s", marker, block.OutputPath),
				Narrative: block.Location.Narrative,
				Location:  block.Location,
				Evidence:  ir.Evidence{Engine: "builtin:tangle", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0, CheckedFiles: 1},
			}
		}
		actualSection := existing[sIdx:eIdx]
		if actualSection != expected {
			return ir.CheckResult{
				Name:      block.Name,
				Category:  block.Category,
				Status:    ir.StatusFail,
				Guarantee: guarantee,
				Summary:   fmt.Sprintf("Drift detected in marker %q of %s (run `nut tangle`)", marker, block.OutputPath),
				Narrative: block.Location.Narrative,
				Location:  block.Location,
				Evidence: ir.Evidence{
					Engine:       "builtin:tangle",
					DurationMs:   float64(time.Since(start).Microseconds()) / 1000.0,
					CheckedFiles: 1,
					Findings:     []ir.Finding{{File: block.OutputPath, Message: "Marker section drifted:\n" + computeLineDiff(expected, actualSection)}},
				},
			}
		}
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    ir.StatusPass,
			Guarantee: guarantee,
			Summary:   fmt.Sprintf("Enforced marker %q in sync: %s", marker, block.OutputPath),
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence:  ir.Evidence{Engine: "builtin:tangle", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0, CheckedFiles: 1},
		}
	}

	if mode == "tangle" {
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
			return enforceErr(block, guarantee, start, fmt.Sprintf("Failed to create parent dir: %v", err))
		}
		if block.HasFlag("append") {
			existing, _ := os.ReadFile(fullPath)
			if !strings.Contains(string(existing), expected) {
				f, err := os.OpenFile(fullPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, perm)
				if err != nil {
					return enforceErr(block, guarantee, start, err.Error())
				}
				_, werr := f.WriteString(expected)
				_ = f.Close()
				if werr != nil {
					return enforceErr(block, guarantee, start, werr.Error())
				}
			}
		} else {
			if err := os.WriteFile(fullPath, []byte(expected), perm); err != nil {
				return enforceErr(block, guarantee, start, fmt.Sprintf("Failed to write file: %v", err))
			}
			if block.Field("chmod") != "" {
				_ = os.Chmod(fullPath, perm)
			}
		}
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    ir.StatusPass,
			Guarantee: guarantee,
			Summary:   fmt.Sprintf("Tangled -> %s (%d bytes)", block.OutputPath, len(expected)),
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence:  ir.Evidence{Engine: "builtin:tangle", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0, CheckedFiles: 1},
		}
	}

	actualBytes, err := os.ReadFile(fullPath)
	if err != nil {
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    ir.StatusFail,
			Guarantee: guarantee,
			Summary:   fmt.Sprintf("Enforced file missing: %s (run `nut tangle`)", block.OutputPath),
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence: ir.Evidence{
				Engine:       "builtin:tangle",
				DurationMs:   float64(time.Since(start).Microseconds()) / 1000.0,
				CheckedFiles: 1,
				Findings:     []ir.Finding{{File: block.OutputPath, Message: "File does not exist. Run `nut tangle` to materialize it."}},
			},
		}
	}

	if block.HasFlag("append") {
		if !strings.Contains(string(actualBytes), expected) {
			return ir.CheckResult{
				Name:      block.Name,
				Category:  block.Category,
				Status:    ir.StatusFail,
				Guarantee: guarantee,
				Summary:   fmt.Sprintf("Appended fragment missing in %s", block.OutputPath),
				Narrative: block.Location.Narrative,
				Location:  block.Location,
				Evidence:  ir.Evidence{Engine: "builtin:tangle", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0, CheckedFiles: 1},
			}
		}
	} else if string(actualBytes) != expected {
		diff := computeLineDiff(expected, string(actualBytes))
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    ir.StatusFail,
			Guarantee: guarantee,
			Summary:   fmt.Sprintf("Drift detected in %s (run `nut tangle` to sync)", block.OutputPath),
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence: ir.Evidence{
				Engine:       "builtin:tangle",
				DurationMs:   float64(time.Since(start).Microseconds()) / 1000.0,
				CheckedFiles: 1,
				Findings:     []ir.Finding{{File: block.OutputPath, Message: fmt.Sprintf("On-disk content differs from spec %q:\n%s", block.Name, diff)}},
			},
		}
	}

	return ir.CheckResult{
		Name:      block.Name,
		Category:  block.Category,
		Status:    ir.StatusPass,
		Guarantee: guarantee,
		Summary:   fmt.Sprintf("Enforced file in sync: %s", block.OutputPath),
		Narrative: block.Location.Narrative,
		Location:  block.Location,
		Evidence:  ir.Evidence{Engine: "builtin:tangle", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0, CheckedFiles: 1},
	}
}

func computeLineDiff(expected, actual string) string {
	expLines := strings.Split(expected, "\n")
	actLines := strings.Split(actual, "\n")
	maxLen := len(expLines)
	if len(actLines) > maxLen {
		maxLen = len(actLines)
	}
	var b strings.Builder
	diffs := 0
	for i := 0; i < maxLen && diffs < 12; i++ {
		var e, a string
		if i < len(expLines) {
			e = expLines[i]
		}
		if i < len(actLines) {
			a = actLines[i]
		}
		if e != a {
			fmt.Fprintf(&b, "L%d:\n  - expected: %s\n  + actual:   %s\n", i+1, e, a)
			diffs++
		}
	}
	return strings.TrimSpace(b.String())
}

func parseFileMode(raw string) os.FileMode {
	if raw == "" {
		return 0o644
	}
	v, err := strconv.ParseUint(strings.TrimSpace(raw), 8, 32)
	if err != nil {
		return 0o644
	}
	return os.FileMode(v)
}

func findMarkerRange(content, marker string) (int, int, bool) {
	pairs := [][2]string{
		{"// nut:begin " + marker, "// nut:end " + marker},
		{"# nut:begin " + marker, "# nut:end " + marker},
		{"<!-- nut:begin " + marker + " -->", "<!-- nut:end " + marker + " -->"},
		{"/* nut:begin " + marker + " */", "/* nut:end " + marker + " */"},
		{"-- nut:begin " + marker, "-- nut:end " + marker},
	}
	for _, p := range pairs {
		si := strings.Index(content, p[0])
		if si < 0 {
			continue
		}
		lineEnd := strings.IndexByte(content[si:], '\n')
		if lineEnd < 0 {
			continue
		}
		bodyStart := si + lineEnd + 1
		ei := strings.Index(content[bodyStart:], p[1])
		if ei < 0 {
			continue
		}
		return bodyStart, bodyStart + ei, true
	}
	return 0, 0, false
}

func runGeneratorCmd(cwd string, block ir.RawBlock, command string) (string, error) {
	timeout := ParseDuration(block.Field("timeout"), 60*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := ShellCommandContext(ctx, command)
	cmd.Dir = cwd
	if sub := block.Field("cwd"); sub != "" {
		if filepath.IsAbs(sub) {
			cmd.Dir = sub
		} else {
			cmd.Dir = filepath.Join(cwd, sub)
		}
	}
	cmd.Env = BuildProcessEnv(block, nil)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := RunShellCommand(cmd)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", fmt.Errorf("generator command timed out after %s", timeout)
	}
	if err != nil {
		return "", fmt.Errorf("%v (%s)", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func runDirEnforce(cwd string, block ir.RawBlock, mode string, guarantee ir.GuaranteeLevel, start time.Time) ir.CheckResult {
	genCmd := block.Field("command")
	if genCmd == "" {
		genCmd = block.Field("run")
	}
	if genCmd == "" {
		return enforceErr(block, guarantee, start, "mode: dir requires `run:` or `command:` using {{out_dir}}")
	}

	tmpDir, err := os.MkdirTemp("", "nut-tangle-dir-*")
	if err != nil {
		return enforceErr(block, guarantee, start, err.Error())
	}
	defer os.RemoveAll(tmpDir)

	rendered := strings.ReplaceAll(genCmd, "{{out_dir}}", tmpDir)
	if _, err := runGeneratorCmd(cwd, block, rendered); err != nil {
		return enforceErr(block, guarantee, start, fmt.Sprintf("dir generator failed: %v", err))
	}

	genFiles := make(map[string][]byte)
	_ = filepath.WalkDir(tmpDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(tmpDir, path)
		if data, rerr := os.ReadFile(path); rerr == nil {
			genFiles[filepath.ToSlash(rel)] = data
		}
		return nil
	})

	targetDir := filepath.Join(cwd, block.OutputPath)
	perm := parseFileMode(block.Field("chmod"))

	if mode == "tangle" {

		_ = filepath.WalkDir(targetDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(targetDir, path)
			if _, keep := genFiles[filepath.ToSlash(rel)]; !keep {
				_ = os.Remove(path)
			}
			return nil
		})
		for rel, data := range genFiles {
			dst := filepath.Join(targetDir, rel)
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return enforceErr(block, guarantee, start, err.Error())
			}
			if err := os.WriteFile(dst, data, perm); err != nil {
				return enforceErr(block, guarantee, start, err.Error())
			}
		}
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    ir.StatusPass,
			Guarantee: guarantee,
			Summary:   fmt.Sprintf("Tangled directory -> %s (%d files)", block.OutputPath, len(genFiles)),
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence:  ir.Evidence{Engine: "builtin:tangle", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0, CheckedFiles: len(genFiles)},
		}
	}

	var findings []ir.Finding
	keys := make([]string, 0, len(genFiles))
	for k := range genFiles {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, rel := range keys {
		dst := filepath.Join(targetDir, rel)
		actual, err := os.ReadFile(dst)
		if err != nil {
			findings = append(findings, ir.Finding{File: filepath.ToSlash(filepath.Join(block.OutputPath, rel)), Message: "Generated file missing (run `nut tangle`)"})
			continue
		}
		if !bytes.Equal(actual, genFiles[rel]) {
			findings = append(findings, ir.Finding{
				File:    filepath.ToSlash(filepath.Join(block.OutputPath, rel)),
				Message: "Generated directory file drifted:\n" + computeLineDiff(string(genFiles[rel]), string(actual)),
			})
		}
	}

	_ = filepath.WalkDir(targetDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(targetDir, path)
		slashRel := filepath.ToSlash(rel)
		if _, expected := genFiles[slashRel]; !expected {
			findings = append(findings, ir.Finding{
				File:    filepath.ToSlash(filepath.Join(block.OutputPath, slashRel)),
				Message: "Stale extra file exists in enforced directory (run `nut tangle` to clean)",
			})
		}
		return nil
	})

	status := ir.StatusPass
	summary := fmt.Sprintf("Enforced directory in sync: %s (%d files)", block.OutputPath, len(genFiles))
	if len(findings) > 0 {
		status = ir.StatusFail
		summary = fmt.Sprintf("Drift detected in %d file(s) under %s", len(findings), block.OutputPath)
	}
	return ir.CheckResult{
		Name:      block.Name,
		Category:  block.Category,
		Status:    status,
		Guarantee: guarantee,
		Summary:   summary,
		Narrative: block.Location.Narrative,
		Location:  block.Location,
		Evidence:  ir.Evidence{Engine: "builtin:tangle", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0, CheckedFiles: len(genFiles), Findings: findings},
	}
}

func enforceErr(block ir.RawBlock, g ir.GuaranteeLevel, start time.Time, msg string) ir.CheckResult {
	return ir.CheckResult{
		Name:      block.Name,
		Category:  block.Category,
		Status:    ir.StatusError,
		Guarantee: g,
		Summary:   msg,
		Narrative: block.Location.Narrative,
		Location:  block.Location,
		Evidence:  ir.Evidence{Engine: "builtin:tangle", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
	}
}
