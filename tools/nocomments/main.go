package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const message = "Do not add comments to explain code or justify workarounds. Refactor the code to be self-explanatory using clear naming, smaller functions, or stricter types."

var skippedDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"testdata":     true,
	"web":          true,
	"pgschema":     true,
}

var allowedGoComment = regexp.MustCompile(`^//(go:[a-z]+|line |export )|^// SPDX-License-Identifier: `)

var allowedSQLComment = regexp.MustCompile(`^-- name: \w+ :(one|many|exec|execrows|execresult|execlastid|copyfrom|batchexec|batchmany|batchone)\s*$|^-- SPDX-License-Identifier: `)

type finding struct {
	path string
	line int
	col  int
	text string
}

func (f finding) String() string {
	return fmt.Sprintf("%s:%d:%d: no-comments: %s\n    %s", f.path, f.line, f.col, message, f.text)
}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	findings, err := scanTree(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	for _, f := range findings {
		fmt.Println(f)
	}
	if len(findings) > 0 {
		fmt.Printf("\n%d comment(s) found.\n", len(findings))
		os.Exit(1)
	}
}

func scanTree(root string) ([]finding, error) {
	var findings []finding
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && skippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		src, err := readIfChecked(path)
		if err != nil || src == nil {
			return err
		}
		found, err := scanFile(path, src)
		findings = append(findings, found...)
		return err
	})
	return findings, err
}

func readIfChecked(path string) ([]byte, error) {
	switch filepath.Ext(path) {
	case ".go", ".sql":
		return os.ReadFile(path)
	default:
		return nil, nil
	}
}

func scanFile(path string, src []byte) ([]finding, error) {
	if filepath.Ext(path) == ".go" {
		return scanGo(path, src)
	}
	return scanSQL(path, src), nil
}

func scanGo(path string, src []byte) ([]finding, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	if ast.IsGenerated(file) {
		return nil, nil
	}
	var findings []finding
	for _, group := range file.Comments {
		for _, c := range group.List {
			if allowedGoComment.MatchString(c.Text) {
				continue
			}
			pos := fset.Position(c.Slash)
			findings = append(findings, finding{path, pos.Line, pos.Column, firstLine(c.Text)})
		}
	}
	return findings, nil
}

func scanSQL(path string, src []byte) []finding {
	var findings []finding
	s := string(src)
	line, col := 1, 1
	advance := func(n int) {
		for _, r := range s[:n] {
			if r == '\n' {
				line, col = line+1, 1
			} else {
				col++
			}
		}
		s = s[n:]
	}
	for s != "" {
		switch {
		case strings.HasPrefix(s, "--"):
			end := strings.IndexByte(s, '\n')
			if end < 0 {
				end = len(s)
			}
			if text := strings.TrimRight(s[:end], "\r"); !allowedSQLComment.MatchString(text) {
				findings = append(findings, finding{path, line, col, text})
			}
			advance(end)
		case strings.HasPrefix(s, "/*"):
			end := strings.Index(s[2:], "*/")
			if end < 0 {
				end = len(s) - 2
			}
			findings = append(findings, finding{path, line, col, firstLine(s[:end+2])})
			advance(min(end+4, len(s)))
		case s[0] == '\'' || s[0] == '"':
			advance(quotedLength(s))
		case s[0] == '$':
			advance(dollarQuotedLength(s))
		default:
			advance(1)
		}
	}
	return findings
}

func quotedLength(s string) int {
	quote := s[0]
	for i := 1; i < len(s); i++ {
		if s[i] != quote {
			continue
		}
		if i+1 < len(s) && s[i+1] == quote {
			i++
			continue
		}
		return i + 1
	}
	return len(s)
}

var dollarTag = regexp.MustCompile(`^\$[A-Za-z_]*\$`)

func dollarQuotedLength(s string) int {
	tag := dollarTag.FindString(s)
	if tag == "" {
		return 1
	}
	end := strings.Index(s[len(tag):], tag)
	if end < 0 {
		return len(s)
	}
	return len(tag) + end + len(tag)
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return strings.TrimSpace(s)
}
