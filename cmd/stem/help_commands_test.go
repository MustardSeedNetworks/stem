// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/help"
)

// localesDir holds the texts of the web UI, by language.
const localesDir = "../../internal/i18n/locales"

// printedCommands returns the commands that this package's messages quote, such
// as the next step after an error.
func printedCommands(t *testing.T) helpTestExamples {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	quoted := regexp.MustCompile("[`']((?:sudo )?stem [a-z][^`']*)[`']")
	var printed helpTestExamples
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		set := token.NewFileSet()
		parsed, parseErr := parser.ParseFile(set, file, nil, 0)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			text, _ := strconv.Unquote(literal.Value)
			for _, m := range quoted.FindAllStringSubmatch(text, -1) {
				printed = append(printed, helpTestExample{source: set.Position(literal.Pos()).String(), command: m[1]})
			}
			return true
		})
	}
	if len(printed) == 0 {
		t.Fatal("found no command in the program's messages; the extraction is broken, not the messages")
	}
	return printed
}

// shownCommands returns every `stem ...` command the CLI help, the program's
// messages and the web UI's texts tell an operator to run, with the place each is from.
func shownCommands(t *testing.T) helpTestExamples {
	t.Helper()
	var shown helpTestExamples
	add := func(source, command string) {
		if command = strings.TrimPrefix(command, "sudo "); strings.HasPrefix(command, "stem ") {
			shown = append(shown, helpTestExample{source: source, command: command})
		}
	}
	for name, command := range help.GetAllCommands() {
		for _, example := range command.Examples {
			add("help command "+name, example.Command)
		}
	}
	for id, tutorial := range help.GetAllTutorials() {
		for _, step := range tutorial.Steps {
			add("tutorial "+id, step.Command)
		}
	}

	for _, example := range printedCommands(t) {
		add(example.source, example.command)
	}

	files, err := filepath.Glob(filepath.Join(localesDir, "*", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	quoted := regexp.MustCompile("(?:`|<code\\d?>)((?:sudo )?stem [^`]*?)(?:`|</code\\d?>)")
	inLocales := 0
	for _, file := range files {
		data, readErr := os.ReadFile(file)
		if readErr != nil {
			t.Fatal(readErr)
		}
		for _, m := range quoted.FindAllStringSubmatch(string(data), -1) {
			add(file, html.UnescapeString(m[1]))
			inLocales++
		}
	}
	if inLocales == 0 {
		t.Fatal("found no command in the web UI's texts; the extraction is broken, not the texts")
	}
	return shown
}

// TestShownCommandsExist holds every command Stem shows to its own reference:
// the subcommand and each flag must be documented there. The help named
// `stem license trial` and `stem reflect --mode`, which never existed.
func TestShownCommandsExist(t *testing.T) {
	commands := help.GetAllCommands()
	for _, example := range shownCommands(t) {
		words := strings.Fields(example.command)[1:]
		command, ok := commands[words[0]]
		if !ok {
			t.Errorf("%s: %q names no command of stem", example.source, example.command)
			continue
		}
		documented := map[string]bool{}
		for _, f := range command.Flags {
			documented[f.Short], documented[f.Long] = true, true
		}
		for _, word := range strings.FieldsFunc(command.Usage, func(r rune) bool { return strings.ContainsRune(" []()|", r) }) {
			documented[word] = true
		}
		for i, word := range words[1:] {
			if word == ">" || word == "|" || strings.HasSuffix(word, ";") {
				break
			}
			name, _, _ := strings.Cut(word, "=")
			switch {
			case strings.HasPrefix(word, "-") && !documented[name]:
				t.Errorf(
					"%s: %q uses %s, which `stem %s` does not have",
					example.source,
					example.command,
					name,
					words[0],
				)
			case i == 0 && words[0] == "license" && !strings.HasPrefix(word, "-"):
				t.Errorf("%s: %q: stem license takes flags only", example.source, example.command)
			}
		}
	}
}
