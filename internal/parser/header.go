package parser

import (
	"strings"
	"unicode"

	"github.com/noponoponopo/nut/internal/ir"
)

type parsedHeader struct {
	category      ir.BlockCategory
	keyword       string
	name          string
	target        string
	extends       string
	via           string
	outputPath    string
	exampleExpect string
	exampleTarget string
	flags         []string
	unknownTokens []string
}

var keywordToCategory = map[string]ir.BlockCategory{

	"define": ir.CategoryDefine, "def": ir.CategoryDefine, "set": ir.CategoryDefine,
	"files": ir.CategoryDefine, "dataset": ir.CategoryDefine, "env": ir.CategoryDefine,
	"engine": ir.CategoryDefine, "plugin": ir.CategoryDefine, "import-syntax": ir.CategoryDefine,

	"enforce": ir.CategoryEnforce, "generate": ir.CategoryEnforce, "gen": ir.CategoryEnforce,
	"export": ir.CategoryEnforce, "tangle": ir.CategoryEnforce, "schema": ir.CategoryEnforce,

	"verify": ir.CategoryVerify, "check": ir.CategoryVerify, "rule": ir.CategoryVerify,
	"forbid": ir.CategoryVerify, "require": ir.CategoryVerify, "test": ir.CategoryVerify,
	"lint": ir.CategoryVerify, "fs": ir.CategoryVerify, "docs": ir.CategoryVerify,
	"property": ir.CategoryVerify, "model": ir.CategoryVerify, "proof": ir.CategoryVerify,
	"invariant": ir.CategoryVerify, "contract": ir.CategoryVerify, "scenario": ir.CategoryVerify,

	"measure": ir.CategoryMeasure, "bench": ir.CategoryMeasure, "benchmark": ir.CategoryMeasure,
	"metric": ir.CategoryMeasure, "probe": ir.CategoryMeasure,

	"evaluate": ir.CategoryEvaluate, "eval": ir.CategoryEvaluate, "budget": ir.CategoryEvaluate,
	"regression": ir.CategoryEvaluate, "objective": ir.CategoryEvaluate, "goal": ir.CategoryEvaluate,

	"operate": ir.CategoryOperate, "gate": ir.CategoryOperate, "workflow": ir.CategoryOperate,
	"tool": ir.CategoryOperate, "exception": ir.CategoryOperate, "policy": ir.CategoryOperate,

	"example": ir.CategoryExample, "sample": ir.CategoryExample, "case": ir.CategoryExample,

	"include": ir.CategoryInclude, "import": ir.CategoryInclude, "load": ir.CategoryInclude, "use": ir.CategoryInclude,
}

var knownFieldKeys = map[string]bool{
	"in": true, "on": true, "files": true, "file": true, "target": true,
	"include": true, "exclude": true, "extend": true, "extends": true, "from": true,
	"union": true, "intersect": true, "subtract": true, "matrix": true,
	"no-default-ignore": true,
	"via":               true, "engine": true, "lang": true, "language": true,
	"pattern": true, "regex": true, "match": true, "multiline": true,
	"ignore-comments": true, "ignore-strings": true, "comment-syntax": true,
	"forbid": true, "forbid-import": true, "forbid import": true, "no-import": true,
	"allow-import": true, "allow import": true, "no-cycles": true,
	"forbid-transitive-import": true, "entrypoint": true, "forbid-internal-import": true,
	"root": true, "import-syntax": true,
	"require": true, "contains": true, "not-contains": true, "exists": true,
	"run": true, "cmd": true, "command": true, "cwd": true, "env": true,
	"timeout": true, "guarantee": true, "level": true, "severity": true,
	"to": true, "output": true, "mode": true, "marker": true, "append": true, "chmod": true,
	"size": true, "gzip-size": true, "max-rss": true, "unit": true,
	"warmup": true, "runs": true, "iterations": true, "max-cv": true, "strict-env": true,
	"metric": true, "metrics": true, "parse": true, "json": true, "yaml": true,
	"toml": true, "ini": true, "env-file": true, "csv": true, "schema": true,
	"baseline": true, "ratchet": true, "description": true, "desc": true,
	"args": true, "when": true, "changed": true, "allow-empty": true,
	"max-lines": true, "max-size": true, "max-files": true,
	"config": true, "policy": true, "rule-file": true, "count": true, "lines": true,
	"naming": true, "pair": true, "forbid-binary": true, "line-ending": true,
	"final-newline": true, "no-bom": true, "check-links": true, "breaking-change": true,
	"depends-on": true, "after": true, "serial": true, "lock": true,
	"setup": true, "teardown": true, "service": true, "healthcheck": true,
	"healthcheck-timeout": true,
	"retries":             true, "seed": true, "isolate-env": true, "redact": true,
	"fix": true, "remediation": true, "format": true, "effects": true, "watch": true,
	"require-pass": true, "trusted-ref": true, "enforce": true, "strict": true,
	"rule": true, "reason": true, "expires": true, "steps": true,
	"assert": true, "requires": true, "ensures": true, "invariant": true,
	"pred": true, "var": true, "let": true,
	"min-guarantee": true, "solver": true,
}

var enforceMetaKeys = map[string]bool{
	"to": true, "output": true, "mode": true, "marker": true, "append": true,
	"chmod": true, "guarantee": true, "level": true, "run": true, "cmd": true,
	"command": true, "when": true, "depends-on": true, "after": true,
	"timeout": true, "env": true, "cwd": true, "isolate-env": true,
	"matrix": true,
}

var knownHeaderFlags = map[string]bool{
	"allow-empty": true, "no-cycles": true, "multiline": true,
	"ignore-comments": true, "ignore-strings": true, "strict-env": true,
	"serial": true, "isolate-env": true, "enforce": true, "strict": true,
	"append": true, "forbid-binary": true, "final-newline": true,
	"no-bom": true, "check-links": true, "no-default-ignore": true,
}

func tokenizeHeader(header string) []string {
	if !strings.ContainsAny(header, `"'`) {
		return strings.Fields(header)
	}
	var tokens []string
	var cur strings.Builder
	var quote rune

	for _, r := range header {
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			continue
		}
		if r == '"' || r == '\'' {
			quote = r
			continue
		}
		if unicode.IsSpace(r) {
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteRune(r)
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func parseHeader(rest string) *parsedHeader {
	tokens := tokenizeHeader(rest)
	if len(tokens) == 0 {
		return nil
	}
	first := strings.ToLower(tokens[0])
	cat, ok := keywordToCategory[first]
	if !ok {
		return nil
	}

	res := &parsedHeader{
		category: cat,
		keyword:  first,
	}

	i := 1
	if cat == ir.CategoryExample && i < len(tokens) {
		expect := strings.ToLower(tokens[i])
		switch expect {
		case "pass", "ok", "valid":
			res.exampleExpect = "pass"
			i++
		case "fail", "ng", "invalid":
			res.exampleExpect = "fail"
			i++
		}
		if i < len(tokens) && !strings.HasPrefix(tokens[i], "-") {
			res.exampleTarget = tokens[i]
			i++
		}
	}

	for i < len(tokens) {
		tok := tokens[i]
		lower := strings.ToLower(tok)

		if (lower == "in" || lower == "on") && i+1 < len(tokens) {
			target := tokens[i+1]
			i += 2
			for strings.HasSuffix(target, ",") && i < len(tokens) {
				target += " " + tokens[i]
				i++
			}
			res.target = strings.TrimRight(target, ", ")
			continue
		}
		if (lower == "extend" || lower == "extends" || lower == "from") && i+1 < len(tokens) {
			res.extends = tokens[i+1]
			i += 2
			continue
		}
		if (lower == "via" || lower == "using") && i+1 < len(tokens) {
			res.via = tokens[i+1]
			i += 2
			continue
		}
		if (tok == "->" || lower == "to") && i+1 < len(tokens) {
			res.outputPath = tokens[i+1]
			i += 2
			continue
		}
		if strings.HasPrefix(tok, "--") {
			flagName := strings.ToLower(strings.TrimPrefix(tok, "--"))
			if knownHeaderFlags[flagName] {
				res.flags = append(res.flags, flagName)
			} else {
				res.unknownTokens = append(res.unknownTokens, tok)
			}
			i++
			continue
		}
		if knownHeaderFlags[lower] {
			res.flags = append(res.flags, lower)
			i++
			continue
		}
		if res.name == "" {
			res.name = tok
			i++
			continue
		}
		res.unknownTokens = append(res.unknownTokens, tok)
		i++
	}

	return res
}

func slugifyHeading(text string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(text)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	runes := []rune(s)
	if len(runes) > 40 {
		s = string(runes[:40])
	}
	return s
}
