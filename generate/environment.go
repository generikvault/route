// Package generate provides source discovery and Go code generation utilities.
package generate

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Environment describes the module, source command and destination package.
type Environment struct {
	Dir, Root, Package, Main string
}

// Discover finds the go:generate command in the entry file for the directory.
func Discover(dir string) (Environment, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return Environment{}, err
	}
	entry := filepath.Base(dir) + ".go"
	path := filepath.Join(dir, entry)
	source, err := os.ReadFile(path)
	if err != nil {
		return Environment{}, err
	}
	file, err := parser.ParseFile(token.NewFileSet(), path, source, parser.PackageClauseOnly)
	if err != nil {
		return Environment{}, err
	}
	main, err := generatorFile(dir, entry, string(source))
	if err != nil {
		return Environment{}, err
	}

	cmd := exec.Command("go", "env", "GOMOD")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return Environment{}, fmt.Errorf("go env GOMOD in %s: %w", dir, err)
	}
	module := strings.TrimSpace(string(out))
	if !filepath.IsAbs(module) || filepath.Base(module) != "go.mod" {
		return Environment{}, fmt.Errorf("%s: no Go module (GOMOD=%q)", dir, module)
	}
	if info, err := os.Stat(module); err != nil || !info.Mode().IsRegular() {
		return Environment{}, fmt.Errorf("%s: invalid module file %q", dir, module)
	}
	return Environment{Dir: dir, Root: filepath.Dir(module), Package: file.Name.Name, Main: main}, nil
}

func generatorFile(dir, entry, source string) (string, error) {
	if file := os.Getenv("GOFILE"); file != "" && file != entry {
		return "", fmt.Errorf("GOFILE=%q: expected the generation directive in %s", file, entry)
	}
	line := 0
	if value := os.Getenv("GOLINE"); value != "" {
		var err error
		line, err = strconv.Atoi(value)
		if err != nil || line < 1 {
			return "", fmt.Errorf("invalid GOLINE %q", value)
		}
	}
	var candidates []string
	for i, text := range strings.Split(source, "\n") {
		if line != 0 && line != i+1 {
			continue
		}
		text, found := strings.CutPrefix(strings.TrimSuffix(text, "\r"), "//go:generate")
		if !found || len(text) == 0 || (text[0] != ' ' && text[0] != '\t') {
			continue
		}
		words, err := directiveWords(text)
		if err != nil {
			return "", fmt.Errorf("%s:%d: %w", entry, i+1, err)
		}
		if len(words) == 3 && words[0] == "go" && words[1] == "run" && strings.HasSuffix(words[2], ".go") {
			name := words[2]
			if !filepath.IsAbs(name) {
				name = filepath.Join(dir, name)
			}
			candidates = append(candidates, name)
		} else if line != 0 {
			return "", fmt.Errorf("%s:%d: expected a direct go run with one explicit Go source file", entry, i+1)
		}
	}
	if len(candidates) != 1 {
		return "", fmt.Errorf("%s: expected one direct go run directive with an explicit Go source file, found %d", entry, len(candidates))
	}
	return candidates[0], nil
}

func directiveWords(line string) ([]string, error) {
	var words []string
	for line = strings.TrimSpace(line); line != ""; line = strings.TrimSpace(line) {
		var word string
		if line[0] == '"' {
			quoted, err := strconv.QuotedPrefix(line)
			if err != nil {
				return nil, err
			}
			word, err = strconv.Unquote(quoted)
			if err != nil {
				return nil, err
			}
			line = line[len(quoted):]
			if line != "" && line[0] != ' ' && line[0] != '\t' {
				return nil, fmt.Errorf("expected whitespace after quoted directive argument")
			}
		} else {
			end := strings.IndexAny(line, " \t")
			if end < 0 {
				end = len(line)
			}
			word, line = line[:end], line[end:]
		}
		words = append(words, os.ExpandEnv(word))
	}
	return words, nil
}
