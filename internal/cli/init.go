package cli

import (
	"fmt"
	"os"
	"path/filepath"
)

type projectPreset struct {
	label      string
	sourceGlob string
	forbidPat  string
	failEx     string
	passEx     string
	testCmd    string
}

func fileExists(cwd, rel string) bool {
	_, err := os.Stat(filepath.Join(cwd, rel))
	return err == nil
}

func dirExists(cwd, rel string) bool {
	info, err := os.Stat(filepath.Join(cwd, rel))
	return err == nil && info.IsDir()
}

func detectSourcePrefix(cwd string, candidates ...string) string {
	for _, c := range candidates {
		if dirExists(cwd, c) {
			return c + "/"
		}
	}
	return ""
}

func detectProjectPreset(cwd string) projectPreset {
	switch {
	case fileExists(cwd, "package.json"):
		testCmd := "npm test"
		if fileExists(cwd, "bun.lock") || fileExists(cwd, "bun.lockb") {
			testCmd = "bun test"
		} else if fileExists(cwd, "pnpm-lock.yaml") {
			testCmd = "pnpm test"
		} else if fileExists(cwd, "yarn.lock") {
			testCmd = "yarn test"
		}
		prefix := detectSourcePrefix(cwd, "src", "app", "lib", "packages")
		return projectPreset{"TypeScript / JavaScript", prefix + "**/*.{ts,tsx,js,jsx,mjs,cjs}\n!**/*.test.*\n!**/*.spec.*", "console.log(", `console.log("debug")`, `logger.info("ready")`, testCmd}
	case fileExists(cwd, "Cargo.toml"):
		prefix := detectSourcePrefix(cwd, "src", "crates")
		return projectPreset{"Rust", prefix + "**/*.rs", "dbg!(", `dbg!(value);`, `tracing::info!(?value);`, "cargo test"}
	case fileExists(cwd, "pyproject.toml") || fileExists(cwd, "requirements.txt"):
		return projectPreset{"Python", "**/*.py\n!**/test_*.py\n!**/*_test.py", "breakpoint()", `breakpoint()`, `logger.debug("ready")`, "pytest"}
	case fileExists(cwd, "go.mod"):
		return projectPreset{"Go", "**/*.go\n!**/*_test.go", "fmt.Println(", `fmt.Println("debug")`, `log.Printf("ready")`, "go test ./..."}
	case fileExists(cwd, "pom.xml") || fileExists(cwd, "build.gradle") || fileExists(cwd, "build.gradle.kts"):
		prefix := detectSourcePrefix(cwd, "src/main", "src")
		testCmd := "./gradlew test"
		if fileExists(cwd, "pom.xml") {
			testCmd = "mvn test"
		}
		return projectPreset{"Java / Kotlin", prefix + "**/*.{java,kt}", "System.out.println(", `System.out.println("debug");`, `logger.info("ready");`, testCmd}
	case fileExists(cwd, "Package.swift"):
		prefix := detectSourcePrefix(cwd, "Sources")
		return projectPreset{"Swift", prefix + "**/*.swift", "print(", `print("debug")`, `logger.info("ready")`, "swift test"}
	case fileExists(cwd, "pubspec.yaml"):
		prefix := detectSourcePrefix(cwd, "lib")
		return projectPreset{"Dart / Flutter", prefix + "**/*.dart", "print(", `print("debug");`, `logger.info("ready");`, "dart test"}
	case fileExists(cwd, "Gemfile"):
		prefix := detectSourcePrefix(cwd, "lib", "app")
		return projectPreset{"Ruby", prefix + "**/*.rb", "binding.pry", `binding.pry`, `logger.info("ready")`, "bundle exec rspec"}
	case fileExists(cwd, "composer.json"):
		prefix := detectSourcePrefix(cwd, "src", "app")
		return projectPreset{"PHP", prefix + "**/*.php", "var_dump(", `var_dump($x);`, `$logger->info("ready");`, "vendor/bin/phpunit"}
	default:
		return projectPreset{"Generic Project", "**/*\n!specs/**\n!README.md", "DO_NOT_COMMIT", "DO_NOT_COMMIT: secret", "safe content", "echo 'Add your test command here'"}
	}
}

func cmdInit(cwd string, args []string) int {
	target := "SPEC.nut"
	if len(args) > 0 {
		target = args[0]
	}
	full := filepath.Join(cwd, target)
	if _, err := os.Stat(full); err == nil {
		fmt.Fprintf(os.Stderr, "File already exists: %s\n", target)
		return 1
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}
	preset := detectProjectPreset(cwd)
	preset.sourceGlob += "\n!" + filepath.ToSlash(filepath.Clean(target))
	starter := fmt.Sprintf("# Project Specification (%s)\n\n<!-- nut:status -->\n<!-- /nut:status -->\n\n```nut define source\n%s\n```\n\n```nut forbid no-debug-leftovers in source\nallow-empty: true\n%s\n```\n\n```nut example fail no-debug-leftovers\n%s\n```\n\n```nut example pass no-debug-leftovers\n%s\n```\n\n```nut test unit-tests\nrun: %s\n```\n",
		preset.label, preset.sourceGlob, preset.forbidPat, preset.failEx, preset.passEx, preset.testCmd)
	if err := os.WriteFile(full, []byte(starter), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}
	fmt.Printf("Created starter specification (%s): %s\nRun `nut check` to verify.\n", preset.label, target)
	return 0
}
