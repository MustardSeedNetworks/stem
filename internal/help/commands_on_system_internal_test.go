package help

import (
	"bytes"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// helpOn is everything `stem help` can print on goos, by topic.
func helpOn(goos string) map[string]string {
	texts := map[string]string{}
	render := func(name string, show func(io.Writer)) {
		var out bytes.Buffer
		show(&out)
		texts[name] = out.String()
	}
	for name, cmd := range GetAllCommands() {
		render("command "+name, func(w io.Writer) { displayCommandOn(w, cmd, goos) })
	}
	for name, test := range GetAllTests() {
		render("test "+name, func(w io.Writer) { displayTestOn(w, test, false, goos) })
	}
	for name, category := range GetAllCategories() {
		render("category "+name, func(w io.Writer) { DisplayCategoryTo(w, category) })
	}
	for name, tutorial := range GetAllTutorials() {
		render("tutorial "+name, func(w io.Writer) { displayTutorialOn(w, tutorial, goos) })
	}
	for name, term := range GetGlossary() {
		render("term "+name, func(w io.Writer) { DisplayGlossaryTermTo(w, term, false) })
	}
	return texts
}

// cmdLine is where < may stand on Windows.
var cmdLine = regexp.MustCompile(`cmd /c "[^"]*"`)

func TestHelpOnWindowsHasNoUnixCommands(t *testing.T) {
	t.Parallel()
	const note = "Run these in a terminal opened as administrator."
	unix := helpOn("linux")
	for topic, text := range helpOn("windows") {
		plain := cmdLine.ReplaceAllString(text, "")
		for _, word := range []string{"sudo", "systemctl", " && ", " < ", " | stem", "stem update --source /", "$ " + colorGreen} {
			if strings.Contains(plain, word) {
				t.Errorf("%s has %q on Windows:\n%s", topic, word, text)
			}
		}
		want := 0
		if strings.Contains(unix[topic], "$ "+colorGreen+"sudo ") {
			want = 1
		}
		if got := strings.Count(text, note); got != want {
			t.Errorf("%s says %d times that it needs an administrator, want %d", topic, got, want)
		}
	}
	if all := strings.Join(slices.Collect(maps.Values(unix)), ""); !strings.Contains(all, "sudo stem update") ||
		strings.Contains(all, note) {
		t.Error("the help on Linux changed too")
	}
}

func TestCommandLines(t *testing.T) {
	t.Parallel()
	const setup = "sudo systemctl stop stem && sudo stem setup --password-stdin < pw && sudo systemctl start stem"
	if got := commandLines("linux", setup); !slices.Equal(got, []string{setup}) {
		t.Errorf("Linux: %q", got)
	}
	want := []string{"stem service stop", `cmd /c "stem setup --password-stdin < pw"`, "stem service start"}
	if got := commandLines("windows", setup); !slices.Equal(got, want) {
		t.Errorf("Windows: %q, want %q", got, want)
	}
}
