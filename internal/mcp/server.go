package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/engine"
	"github.com/noponoponopo/nut/internal/ir"
	"github.com/noponoponopo/nut/internal/parser"
	"github.com/noponoponopo/nut/internal/runner"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id,omitempty"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func ServeStdio(cwd string, defaultSpecs []string) error {
	return serveStreams(os.Stdin, os.Stdout, cwd, defaultSpecs)
}

func serveStreams(r io.Reader, w io.Writer, cwd string, defaultSpecs []string) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(w)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			_ = enc.Encode(rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32700, Message: "parse error"},
			})
			continue
		}
		if req.ID == nil {
			continue
		}
		resp := handleRequest(cwd, defaultSpecs, req)
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil && err != io.EOF {
		return err
	}
	return nil
}

func buildToolsList(cwd string, defaultSpecs []string) []map[string]any {
	tools := []map[string]any{
		{
			"name":        "nut_check",
			"description": "Run deterministic verification rules, enforce drift checks, self-tests, and ratchet guard.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"spec":          map[string]any{"type": "string", "description": "Optional spec Markdown path"},
					"block":         map[string]any{"type": "string", "description": "Optional single block name"},
					"changed":       map[string]any{"type": "boolean", "description": "Scope to git changed files"},
					"changed_base":  map[string]any{"type": "string", "description": "Optional git base ref for PR diff"},
					"affected":      map[string]any{"type": "boolean", "description": "Include reverse import dependents"},
					"min_guarantee": map[string]any{"type": "string", "description": "Minimum guarantee level (formal|type|static|contract|property|e2e|test|custom)"},
					"no_cache":      map[string]any{"type": "boolean", "description": "Disable content-addressed check cache"},
					"no_ratchet":    map[string]any{"type": "boolean", "description": "Skip ratchet lock verification"},
					"ratchet_base":  map[string]any{"type": "string", "description": "Optional git base ref for ratchet lock"},
				},
			},
		},
		{
			"name":        "nut_bench",
			"description": "Run benchmarks/measurements and evaluate budgets, regressions, and multi-objective goals.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"spec":          map[string]any{"type": "string"},
					"block":         map[string]any{"type": "string", "description": "Optional single measurement block name"},
					"against":       map[string]any{"type": "string", "description": "baseline | run:<id> | run:latest | git:<ref>"},
					"save_baseline": map[string]any{"type": "boolean", "description": "Save passing measurements to .nut/baseline.json"},
				},
			},
		},
		{
			"name":        "nut_gate",
			"description": "Run a named quality gate from the specification.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":          map[string]any{"type": "string", "description": "Gate name (e.g. quick, merge)"},
					"spec":          map[string]any{"type": "string"},
					"min_guarantee": map[string]any{"type": "string"},
					"ratchet_base":  map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "nut_fix",
			"description": "Run `tangle` for enforce blocks and `fix:` auto-remediation commands for verify blocks, then re-verify.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"block": map[string]any{"type": "string"},
					"spec":  map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "nut_tangle",
			"description": "Materialize enforced files defined by `nut enforce` blocks.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"block": map[string]any{"type": "string"},
					"spec":  map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "nut_selftest",
			"description": "Run all `nut example pass` / `nut example fail` self-tests against their target rules.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"spec": map[string]any{"type": "string"}},
			},
		},
		{
			"name":        "nut_validate",
			"description": "Meta-validate the specification (duplicates, broken references, missing examples, UNVERIFIED headings).",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"spec": map[string]any{"type": "string"}},
			},
		},
		{
			"name":        "nut_explain",
			"description": "Inspect rationale, source location, guarantee level, and ratchet lock for a block.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"block": map[string]any{"type": "string"},
					"spec":  map[string]any{"type": "string"},
				},
				"required": []string{"block"},
			},
		},
		{
			"name":        "nut_runs",
			"description": "List recent recorded runs from .nut/runs/ for auditing or replay.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"limit": map[string]any{"type": "integer", "description": "Maximum number of runs to return (default 20)"},
				},
			},
		},
		{
			"name":        "nut_frontier",
			"description": "Compute the Pareto frontier from historical benchmark runs.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"spec": map[string]any{"type": "string"}},
			},
		},
		{
			"name":        "nut_list_blocks",
			"description": "List all executable blocks defined in the project's Markdown specifications.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"spec": map[string]any{"type": "string"}},
			},
		},
	}

	if specFiles, err := runner.DiscoverSpecFiles(cwd, defaultSpecs); err == nil && len(specFiles) > 0 {
		if spec, err := parser.LoadSpecs(specFiles); err == nil {
			if ctx, err := runner.BuildSpecContext(cwd, spec); err == nil {
				for name, tb := range ctx.Tools {
					desc := tb.Field("description")
					if desc == "" {
						desc = tb.Field("desc")
					}
					if desc == "" {
						desc = fmt.Sprintf("Run spec-defined tool %q", name)
					}
					if eff := tb.Field("effects"); eff != "" {
						desc += fmt.Sprintf(" [effects: %s]", eff)
					}
					tools = append(tools, map[string]any{
						"name":        "tool_" + name,
						"description": desc,
						"inputSchema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"args": map[string]any{"type": "string", "description": "Optional arguments passed via NUT_ARGS"},
							},
						},
					})
				}
			}
		}
	}
	return tools
}

func handleRequest(cwd string, defaultSpecs []string, req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": ir.AppName, "version": ir.ResolvedVersion()},
			},
		}

	case "tools/list":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": buildToolsList(cwd, defaultSpecs)},
		}

	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params"}}
		}
		out, err := dispatchTool(cwd, defaultSpecs, params.Name, params.Arguments)
		if err != nil {
			return rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result:  map[string]any{"isError": true, "content": []map[string]any{{"type": "text", "text": err.Error()}}},
			}
		}
		pretty, _ := json.MarshalIndent(out, "", "  ")
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"content": []map[string]any{{"type": "text", "text": string(pretty)}}},
		}

	default:
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}}
	}
}

func dispatchTool(cwd string, defaultSpecs []string, name string, args map[string]any) (any, error) {
	if name == "nut_runs" {
		limit := 20
		if f, ok := args["limit"].(float64); ok && int(f) > 0 {
			limit = int(f)
		}
		return runner.ListRunRecords(cwd, limit)
	}

	specs := defaultSpecs
	if s, ok := args["spec"].(string); ok && s != "" {
		specs = []string{s}
	}
	specFiles, err := runner.DiscoverSpecFiles(cwd, specs)
	if err != nil {
		return nil, err
	}
	if len(specFiles) == 0 {
		return nil, fmt.Errorf("no specification files found")
	}
	spec, err := parser.LoadSpecs(specFiles)
	if err != nil {
		return nil, err
	}
	ctx, err := runner.BuildSpecContext(cwd, spec)
	if err != nil {
		return nil, err
	}

	if strings.HasPrefix(name, "tool_") {
		tName := strings.TrimPrefix(name, "tool_")
		tb, ok := ctx.Tools[tName]
		if !ok {
			return nil, fmt.Errorf("unknown spec tool: %s", tName)
		}
		extra := map[string]string{}
		if a, ok := args["args"].(string); ok && a != "" {
			extra["NUT_ARGS"] = a
		}
		return engine.RunShellCheck(cwd, tb, extra, ir.GuaranteeCustom), nil
	}

	switch name {
	case "nut_list_blocks":
		type item struct {
			Name      string            `json:"name"`
			Category  ir.BlockCategory  `json:"category"`
			Keyword   string            `json:"keyword"`
			Target    string            `json:"target,omitempty"`
			Guarantee ir.GuaranteeLevel `json:"guarantee,omitempty"`
			File      string            `json:"file"`
			Line      int               `json:"line"`
		}
		var list []item
		for _, b := range spec.Blocks {
			var g ir.GuaranteeLevel
			if b.Category == ir.CategoryVerify || b.Category == ir.CategoryEnforce {
				g = runner.InferGuarantee(b)
			}
			list = append(list, item{
				Name: b.Name, Category: b.Category, Keyword: b.Keyword, Target: b.Target,
				Guarantee: g, File: b.Location.File, Line: b.Location.Line,
			})
		}
		return list, nil

	case "nut_validate":
		return runner.ValidateSpec(ctx), nil

	case "nut_explain":
		blkName, _ := args["block"].(string)
		b, ok := ctx.BlocksByName[blkName]
		if !ok {
			return nil, fmt.Errorf("unknown block: %s", blkName)
		}
		lock, _ := runner.LoadRatchetLock(cwd)
		var locked *ir.RatchetEntry
		if lock != nil {
			if e, exists := lock.Entries[blkName]; exists {
				locked = &e
			}
		}
		return map[string]any{
			"name": b.Name, "category": b.Category, "keyword": b.Keyword,
			"guarantee": runner.InferGuarantee(b), "target": b.Target,
			"location": b.Location, "ratchet_lock": locked,
		}, nil

	case "nut_frontier":
		pts, dirs, err := runner.ComputeParetoFrontier(cwd, ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"objectives": dirs, "frontier": pts}, nil

	case "nut_tangle":
		var only map[string]bool
		if blk, ok := args["block"].(string); ok && blk != "" {
			only = map[string]bool{blk: true}
		}
		return runner.RunTangle(ctx, only), nil

	case "nut_fix":
		var only map[string]bool
		if blk, ok := args["block"].(string); ok && blk != "" {
			only = map[string]bool{blk: true}
		}
		fixes := runner.RunFix(ctx, only)
		checks := runner.RunVerifications(ctx, only)
		return append(fixes, checks...), nil

	case "nut_selftest":
		return runner.RunSelfTests(ctx), nil

	case "nut_gate":
		gName, _ := args["name"].(string)
		minG, _ := args["min_guarantee"].(string)
		rBase, _ := args["ratchet_base"].(string)
		return runner.RunGate(cwd, ctx, ctx.Spec.Files, gName, runner.GateOptions{
			MinGuarantee: minG,
			RatchetBase:  rBase,
		})

	case "nut_check":
		start := time.Now()
		if nc, _ := args["no_cache"].(bool); nc {
			ctx.NoCache = true
		}
		if ch, _ := args["changed"].(bool); ch {
			ctx.ChangedActive = true
			base, _ := args["changed_base"].(string)
			changed, err := runner.DetectGitChangedFiles(cwd, base)
			if err != nil {
				return nil, fmt.Errorf("changed: could not detect git changes: %w", err)
			}
			if aff, _ := args["affected"].(bool); aff {
				changed = runner.ExpandAffectedFiles(cwd, changed)
			}
			ctx.ChangedSet = changed
		}
		var only map[string]bool
		if blk, ok := args["block"].(string); ok && blk != "" {
			only = map[string]bool{blk: true}
		}
		minG, _ := args["min_guarantee"].(string)
		checks := runner.EnforceMinGuarantee(runner.RunVerifications(ctx, only), minG, ir.SourceLocation{}, "check")
		selfTests := runner.RunSelfTests(ctx)
		var ratchet []ir.CheckResult
		if noR, _ := args["no_ratchet"].(bool); !noR {
			rBase, _ := args["ratchet_base"].(string)
			ratchet = runner.CheckRatchetWithBase(cwd, ctx, rBase)
		}

		var statuses []ir.Status
		for _, c := range checks {
			statuses = append(statuses, c.Status)
		}
		for _, s := range selfTests {
			statuses = append(statuses, s.Status)
		}
		for _, r := range ratchet {
			statuses = append(statuses, r.Status)
		}
		if len(ctx.Spec.Diagnostics) > 0 {
			statuses = append(statuses, ir.StatusError)
		}
		return ir.RunReport{
			Timestamp: time.Now().UTC().Format(time.RFC3339),
			Cwd:       cwd, SpecFiles: ctx.Spec.Files,
			Overall: ir.CombineStatuses(statuses), Checks: checks, SelfTests: selfTests, Ratchet: ratchet,
			DurationMs: float64(time.Since(start).Microseconds()) / 1000.0,
		}, nil

	case "nut_bench":
		if len(ctx.Spec.Diagnostics) > 0 {
			return nil, fmt.Errorf("spec has %d parse diagnostic(s); fix them before benchmarking", len(ctx.Spec.Diagnostics))
		}
		start := time.Now()
		against, _ := args["against"].(string)
		saveBase, _ := args["save_baseline"].(bool)
		var only map[string]bool
		if blk, ok := args["block"].(string); ok && blk != "" {
			only = map[string]bool{blk: true}
		}
		baseline, err := runner.LoadComparisonBaseline(cwd, against)
		if err != nil && against != "" {
			return nil, fmt.Errorf("against baseline: %w", err)
		}
		metrics := runner.RunMeasures(ctx, only)
		partial := len(only) > 0
		evals := runner.RunBenchmarkEvaluations(ctx, metrics, baseline, partial, saveBase)
		if saveBase {
			canSave := true
			for _, e := range evals {
				if e.Status == ir.StatusFail || e.Status == ir.StatusError {
					canSave = false
					break
				}
			}
			if canSave {
				if err := runner.SaveBaseline(cwd, metrics, partial); err != nil {
					return nil, err
				}
			}
		}
		var statuses []ir.Status
		for _, m := range metrics {
			statuses = append(statuses, m.Status)
		}
		for _, e := range evals {
			statuses = append(statuses, e.Status)
		}
		return ir.RunReport{
			Timestamp: time.Now().UTC().Format(time.RFC3339),
			Cwd:       cwd, SpecFiles: ctx.Spec.Files,
			Overall: ir.CombineStatuses(statuses), Metrics: metrics, Evaluations: evals,
			DurationMs: float64(time.Since(start).Microseconds()) / 1000.0,
		}, nil

	default:
		return nil, fmt.Errorf("unknown tool: %s", name)
	}
}
