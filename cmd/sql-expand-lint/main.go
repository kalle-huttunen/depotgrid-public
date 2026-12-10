package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	reLineComment  = regexp.MustCompile(`--[^\n]*`)
	reDropTableCol = regexp.MustCompile(`(?i)\bDROP\s+(TABLE|COLUMN)\b`)
	reRename       = regexp.MustCompile(`(?i)\bRENAME\s+(TO|COLUMN|TABLE)\b`)
	reAlterType    = regexp.MustCompile(`(?i)\bALTER\s+COLUMN\s+[A-Za-z0-9_"]+\s+(SET\s+DATA\s+)?TYPE\b`)
	reAddNotNull   = regexp.MustCompile(`(?i)\bADD\s+COLUMN\s+(?:IF\s+NOT\s+EXISTS\s+)?[A-Za-z0-9_"]+\s+[A-Za-z0-9_()]+(?:\s+NOT\s+NULL)\b`)
	reHasDefault   = regexp.MustCompile(`(?i)\bDEFAULT\b`)
	reCreateIdx    = regexp.MustCompile(`(?i)\bCREATE\s+(?:UNIQUE\s+)?INDEX\b`)
	reConcurrently = regexp.MustCompile(`(?i)\bCREATE\s+(?:UNIQUE\s+)?INDEX\s+CONCURRENTLY\b`)
	reSelectStar   = regexp.MustCompile(`(?i)\bSELECT\s+\*\s+FROM\b|\bRETURNING\s+\*`)
)

// LintExpandSQL validates one expand-phase SQL script against zero-downtime rollout rules.
func LintExpandSQL(filename, sqlText string) []string {
	cleaned := reLineComment.ReplaceAllString(sqlText, "")
	statements := strings.Split(cleaned, ";")
	var violations []string

	for _, rawStmt := range statements {
		stmt := strings.TrimSpace(rawStmt)
		if stmt == "" {
			continue
		}
		if reDropTableCol.MatchString(stmt) {
			violations = append(violations, fmt.Sprintf("%s: destructive DROP TABLE/COLUMN forbidden in expand migration", filename))
		}
		if reRename.MatchString(stmt) {
			violations = append(violations, fmt.Sprintf("%s: RENAME TABLE/COLUMN forbidden in expand migration", filename))
		}
		if reAlterType.MatchString(stmt) {
			violations = append(violations, fmt.Sprintf("%s: ALTER COLUMN TYPE forbidden in expand migration", filename))
		}
		if reAddNotNull.MatchString(stmt) && !reHasDefault.MatchString(stmt) {
			violations = append(violations, fmt.Sprintf("%s: ADD COLUMN NOT NULL without DEFAULT breaks v1 inserts", filename))
		}
		if reCreateIdx.MatchString(stmt) && !reConcurrently.MatchString(stmt) {
			violations = append(violations, fmt.Sprintf("%s: CREATE INDEX must use CONCURRENTLY in expand migration", filename))
		}
	}
	return violations
}

// LintGoSQLQueries rejects SELECT * and RETURNING * inside Go service code.
func LintGoSQLQueries(filename, goSource string) []string {
	var violations []string
	for lineNo, line := range strings.Split(goSource, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		if reSelectStar.MatchString(line) {
			violations = append(violations, fmt.Sprintf("%s:%d: SELECT * / RETURNING * forbidden (breaks expand-phase v1 row scans)", filename, lineNo+1))
		}
	}
	return violations
}

func lintDirectories(expandDir, goDir string) ([]string, error) {
	var allViolations []string
	if expandDir != "" {
		entries, err := os.ReadDir(expandDir)
		if err != nil {
			return nil, fmt.Errorf("read expand dir %s: %w", expandDir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
				continue
			}
			full := filepath.Join(expandDir, entry.Name())
			body, err := os.ReadFile(full)
			if err != nil {
				return nil, fmt.Errorf("read sql file %s: %w", full, err)
			}
			allViolations = append(allViolations, LintExpandSQL(full, string(body))...)
		}
	}

	if goDir != "" {
		if _, err := os.Stat(goDir); err == nil {
			err := filepath.WalkDir(goDir, func(path string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
					return nil
				}
				body, err := os.ReadFile(path)
				if err != nil {
					return fmt.Errorf("read go file %s: %w", path, err)
				}
				allViolations = append(allViolations, LintGoSQLQueries(path, string(body))...)
				return nil
			})
			if err != nil {
				return nil, fmt.Errorf("walk go dir %s: %w", goDir, err)
			}
		}
	}
	return allViolations, nil
}

func main() {
	expandDir := flag.String("expand-dir", "migrations/expand", "directory containing expand SQL migrations")
	goDir := flag.String("go-dir", "services", "directory containing Go service source files")
	flag.Parse()

	violations, err := lintDirectories(*expandDir, *goDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sql-expand-lint error: %v\n", err)
		os.Exit(2)
	}
	if len(violations) > 0 {
		for _, v := range violations {
			fmt.Fprintln(os.Stderr, "VIOLATION:", v)
		}
		os.Exit(1)
	}
	fmt.Println("OK: expand migrations and Go SQL queries satisfy zero-downtime rules")
}
