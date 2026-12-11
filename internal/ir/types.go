package ir

type BlockCategory string

type Status string

type GuaranteeLevel string

type SourceLocation struct {
	File        string   `json:"file"`
	Line        int      `json:"line"`
	EndLine     int      `json:"end_line"`
	HeadingPath []string `json:"heading_path,omitempty"`
	Narrative   string   `json:"narrative,omitempty"`
}

type HeadingSection struct {
	File       string   `json:"file"`
	Line       int      `json:"line"`
	Path       []string `json:"path"`
	HasProse   bool     `json:"has_prose"`
	BlockCount int      `json:"block_count"`
}

type RawBlock struct {
	Category      BlockCategory       `json:"category"`
	Keyword       string              `json:"keyword"`
	Name          string              `json:"name"`
	Target        string              `json:"target,omitempty"`
	Extends       string              `json:"extends,omitempty"`
	Via           string              `json:"via,omitempty"`
	OutputPath    string              `json:"output_path,omitempty"`
	ExampleExpect string              `json:"example_expect,omitempty"`
	ExampleTarget string              `json:"example_target,omitempty"`
	Flags         []string            `json:"flags,omitempty"`
	Body          string              `json:"body"`
	Fields        map[string][]string `json:"fields,omitempty"`
	Lines         []string            `json:"lines,omitempty"`
	Location      SourceLocation      `json:"location"`
}

type ParseDiagnostic struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

type NutSpec struct {
	Files       []string          `json:"files"`
	Blocks      []RawBlock        `json:"blocks"`
	Headings    []HeadingSection  `json:"headings,omitempty"`
	Diagnostics []ParseDiagnostic `json:"diagnostics,omitempty"`
}

type Finding struct {
	RuleID      string `json:"rule_id,omitempty"`
	File        string `json:"file,omitempty"`
	Line        int    `json:"line,omitempty"`
	Column      int    `json:"column,omitempty"`
	Message     string `json:"message"`
	Snippet     string `json:"snippet,omitempty"`
	Remediation string `json:"remediation,omitempty"`
}

type Evidence struct {
	Engine       string    `json:"engine"`
	Command      string    `json:"command,omitempty"`
	DurationMs   float64   `json:"duration_ms"`
	CheckedFiles int       `json:"checked_files,omitempty"`
	Findings     []Finding `json:"findings,omitempty"`
	Stdout       string    `json:"stdout,omitempty"`
	Stderr       string    `json:"stderr,omitempty"`
}

type CheckResult struct {
	Name      string         `json:"name"`
	Category  BlockCategory  `json:"category"`
	Status    Status         `json:"status"`
	Severity  string         `json:"severity,omitempty"`
	Guarantee GuaranteeLevel `json:"guarantee"`
	Summary   string         `json:"summary"`
	Narrative string         `json:"narrative,omitempty"`
	Flaky     bool           `json:"flaky,omitempty"`
	Attempts  int            `json:"attempts,omitempty"`
	Cached    bool           `json:"cached,omitempty"`
	Location  SourceLocation `json:"location"`
	Evidence  Evidence       `json:"evidence"`
}

type MetricSample struct {
	Name           string         `json:"name"`
	Value          float64        `json:"value"`
	Unit           string         `json:"unit"`
	Samples        []float64      `json:"samples,omitempty"`
	Mean           float64        `json:"mean,omitempty"`
	Median         float64        `json:"median,omitempty"`
	Min            float64        `json:"min,omitempty"`
	Max            float64        `json:"max,omitempty"`
	P95            float64        `json:"p95,omitempty"`
	StdDev         float64        `json:"std_dev,omitempty"`
	CV             float64        `json:"cv,omitempty"`
	CI95           float64        `json:"ci95,omitempty"`
	EnvFingerprint string         `json:"env_fingerprint,omitempty"`
	Status         Status         `json:"status"`
	Engine         string         `json:"engine"`
	DurationMs     float64        `json:"duration_ms"`
	Location       SourceLocation `json:"location"`
	Error          string         `json:"error,omitempty"`
}

type EvaluationItem struct {
	Expression string  `json:"expression"`
	Status     Status  `json:"status"`
	Actual     float64 `json:"actual,omitempty"`
	Threshold  float64 `json:"threshold,omitempty"`
	Baseline   float64 `json:"baseline,omitempty"`
	Unit       string  `json:"unit,omitempty"`
	Message    string  `json:"message"`
}

type EvaluationResult struct {
	Name     string           `json:"name"`
	Status   Status           `json:"status"`
	Summary  string           `json:"summary"`
	Details  []EvaluationItem `json:"details,omitempty"`
	Location SourceLocation   `json:"location"`
}

type BudgetConstraint struct {
	Op         string  `json:"op"`
	Value      float64 `json:"value"`
	Unit       string  `json:"unit"`
	ExactValue string  `json:"exact_value,omitempty"`
}

type RelativeBudgetConstraint struct {
	Op          string  `json:"op"`
	Arith       string  `json:"arith,omitempty"`
	Factor      float64 `json:"factor,omitempty"`
	Unit        string  `json:"unit,omitempty"`
	ExactFactor string  `json:"exact_factor,omitempty"`
}

type RatchetEntry struct {
	Name            string                              `json:"name"`
	Category        BlockCategory                       `json:"category"`
	Guarantee       GuaranteeLevel                      `json:"guarantee"`
	ContentHash     string                              `json:"content_hash"`
	ExecutionHash   string                              `json:"execution_hash,omitempty"`
	FailExamples    int                                 `json:"fail_examples"`
	Budgets         map[string]BudgetConstraint         `json:"budgets,omitempty"`
	RelativeBudgets map[string]RelativeBudgetConstraint `json:"relative_budgets,omitempty"`
	GateRequires    []string                            `json:"gate_requires,omitempty"`
}

type RatchetLock struct {
	Version   int                     `json:"version"`
	UpdatedAt string                  `json:"updated_at"`
	Reason    string                  `json:"reason,omitempty"`
	Entries   map[string]RatchetEntry `json:"entries"`
}

type ProvenanceRecord struct {
	RunID          string `json:"run_id"`
	Timestamp      string `json:"timestamp"`
	GitCommit      string `json:"git_commit,omitempty"`
	SpecHash       string `json:"spec_hash"`
	EnvFingerprint string `json:"env_fingerprint"`
	Seed           string `json:"seed,omitempty"`
	Command        string `json:"command,omitempty"`
}

type RunReport struct {
	RunID       string             `json:"run_id,omitempty"`
	Timestamp   string             `json:"timestamp"`
	Cwd         string             `json:"cwd"`
	SpecFiles   []string           `json:"spec_files"`
	Overall     Status             `json:"overall"`
	Provenance  *ProvenanceRecord  `json:"provenance,omitempty"`
	Checks      []CheckResult      `json:"checks,omitempty"`
	SelfTests   []CheckResult      `json:"self_tests,omitempty"`
	Metrics     []MetricSample     `json:"metrics,omitempty"`
	Evaluations []EvaluationResult `json:"evaluations,omitempty"`
	Ratchet     []CheckResult      `json:"ratchet,omitempty"`
	DurationMs  float64            `json:"duration_ms"`
}

const (
	CategoryDefine   BlockCategory = "define"
	CategoryEnforce  BlockCategory = "enforce"
	CategoryVerify   BlockCategory = "verify"
	CategoryMeasure  BlockCategory = "measure"
	CategoryEvaluate BlockCategory = "evaluate"
	CategoryOperate  BlockCategory = "operate"
	CategoryExample  BlockCategory = "example"
	CategoryInclude  BlockCategory = "include"
)

const (
	StatusPass         Status = "PASS"
	StatusWarn         Status = "WARN"
	StatusSkipped      Status = "SKIPPED"
	StatusFail         Status = "FAIL"
	StatusError        Status = "ERROR"
	StatusUnsupported  Status = "UNSUPPORTED"
	StatusInconclusive Status = "INCONCLUSIVE"
	StatusIncomparable Status = "INCOMPARABLE"
)

const (
	GuaranteeFormal   GuaranteeLevel = "formal"
	GuaranteeType     GuaranteeLevel = "type"
	GuaranteeStatic   GuaranteeLevel = "static"
	GuaranteeContract GuaranteeLevel = "contract"
	GuaranteeProperty GuaranteeLevel = "property"
	GuaranteeTest     GuaranteeLevel = "test"
	GuaranteeE2E      GuaranteeLevel = "e2e"
	GuaranteeRuntime  GuaranteeLevel = "runtime"
	GuaranteeCustom   GuaranteeLevel = "custom"
)

var GuaranteeRank = map[GuaranteeLevel]int{
	GuaranteeFormal:   80,
	GuaranteeType:     70,
	GuaranteeStatic:   60,
	GuaranteeContract: 55,
	GuaranteeProperty: 45,
	GuaranteeTest:     35,
	GuaranteeE2E:      30,
	GuaranteeRuntime:  20,
	GuaranteeCustom:   10,
}

func (b RawBlock) Field(key string) string {
	vals := b.Fields[key]
	if len(vals) == 0 {
		return ""
	}
	return vals[0]
}

func (b RawBlock) HasFlag(flag string) bool {
	for _, f := range b.Flags {
		if f == flag {
			return true
		}
	}
	return b.Field(flag) == "true"
}

func CombineStatuses(statuses []Status) Status {
	if len(statuses) == 0 {
		return StatusInconclusive
	}
	hasFail := false
	hasUnsupported := false
	hasInconclusive := false
	hasIncomparable := false
	hasWarn := false
	hasPass := false
	for _, s := range statuses {
		switch s {
		case StatusError:
			return StatusError
		case StatusFail:
			hasFail = true
		case StatusUnsupported:
			hasUnsupported = true
		case StatusIncomparable:
			hasIncomparable = true
		case StatusInconclusive:
			hasInconclusive = true
		case StatusWarn:
			hasWarn = true
		case StatusPass:
			hasPass = true
		}
	}
	if hasFail {
		return StatusFail
	}
	if hasUnsupported {
		return StatusUnsupported
	}
	if hasIncomparable {
		return StatusIncomparable
	}
	if hasInconclusive {
		return StatusInconclusive
	}
	if hasWarn {
		return StatusWarn
	}
	if hasPass {
		return StatusPass
	}
	return StatusSkipped
}

func StatusExitCode(s Status) int {
	switch s {
	case StatusPass, StatusWarn, StatusSkipped:
		return 0
	case StatusFail:
		return 1
	default:
		return 2
	}
}
