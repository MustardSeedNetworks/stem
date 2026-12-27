// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/help"
	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/servicetest"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
)

// uiHelpDir holds the web UI's copy of the help topics and tutorials.
const uiHelpDir = "../../ui/src/data/help"

// helpTestExample is one documented `stem test` invocation and where it lives.
type helpTestExample struct {
	source  string
	command string
}

// helpTestExamples gathers documented `stem test` invocations by source.
type helpTestExamples []helpTestExample

func (e *helpTestExamples) add(source, command string) {
	if strings.HasPrefix(command, "stem test ") {
		*e = append(*e, helpTestExample{source: source, command: command})
	}
}

// addLines adds each line of prose that is itself an invocation.
func (e *helpTestExamples) addLines(source, text string) {
	for line := range strings.Lines(text) {
		e.add(source, strings.TrimSpace(line))
	}
}

func (e *helpTestExamples) addExamples(source string, examples []help.Example) {
	for _, example := range examples {
		e.add(source, example.Command)
	}
}

// goHelpTestExamples collects every `stem test` invocation the CLI help
// shows: topic and command examples, and tutorial step commands.
func goHelpTestExamples() helpTestExamples {
	var examples helpTestExamples
	for id, topic := range help.GetAllTests() {
		examples.addExamples("help topic "+id, topic.Examples)
		for _, issue := range topic.CommonIssues {
			examples.addLines("help topic "+id, issue.Solution)
		}
	}
	for name, command := range help.GetAllCommands() {
		examples.addExamples("help command "+name, command.Examples)
	}
	for id, tutorial := range help.GetAllTutorials() {
		for _, step := range tutorial.Steps {
			examples.add("tutorial "+id, step.Command)
			examples.addLines("tutorial "+id, step.Content)
		}
	}
	return examples
}

// uiHelpTestExamples collects every `command:` string in the web UI's help
// data that runs `stem test`, with or without sudo.
func uiHelpTestExamples(t *testing.T) helpTestExamples {
	t.Helper()

	files, err := filepath.Glob(filepath.Join(uiHelpDir, "*.ts"))
	if err != nil {
		t.Fatal(err)
	}
	nested, err := filepath.Glob(filepath.Join(uiHelpDir, "tests", "*.ts"))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`command:\s*'(?:sudo )?(stem test [^']*)'`)

	var examples helpTestExamples
	for _, file := range append(files, nested...) {
		data, readErr := os.ReadFile(file)
		if readErr != nil {
			t.Fatal(readErr)
		}
		for _, m := range re.FindAllStringSubmatch(string(data), -1) {
			examples.add(file, m[1])
		}
	}
	return examples
}

// isRunFlag reports whether a flag selects the run rather than a test's
// configuration, so that every test type honours it.
func isRunFlag(arg string) bool {
	switch arg {
	case "-i", "--interface", "--peer", "--peer-port", "-t", "--type", "--json", "--csv":
		return true
	}
	return false
}

// exampleArgs returns the arguments after `stem test`, up to any shell
// redirect or pipe, and the configuration flags among them.
func exampleArgs(command string) ([]string, []string) {
	args := strings.Fields(command)[2:]
	for i, arg := range args {
		if arg == ">" || arg == "|" {
			args = args[:i]
			break
		}
	}
	var configFlags []string
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") && !isRunFlag(arg) {
			configFlags = append(configFlags, arg)
		}
	}
	return args, configFlags
}

// checkHelpExample applies to one example the checks testCmd applies before
// it contacts the daemon, and checks that every configuration flag reaches
// each test type the example runs.
func checkHelpExample(t *testing.T, example helpTestExample) {
	t.Helper()

	args, configFlags := exampleArgs(example.command)
	flags, err := parseTestFlags(args)
	if err != nil {
		t.Errorf("%s: %q does not parse: %v", example.source, example.command, err)
		return
	}
	if flags.iface == "" || flags.peer == "" {
		t.Errorf("%s: %q lacks -i or --peer", example.source, example.command)
	}
	seconds, err := validateDuration(flags.duration)
	if err != nil {
		t.Errorf("%s: %q: %v", example.source, example.command, err)
	}
	frameSizes := parseFrameSizes(flags.frameSizes)
	if len(frameSizes) == 0 {
		t.Errorf("%s: %q has no valid frame size", example.source, example.command)
	}
	for name := range strings.SplitSeq(flags.testTypes, ",") {
		switch {
		case services.GetModuleForTest(name) == nil:
			t.Errorf("%s: %q names test type %q, which no module registers",
				example.source, example.command, name)
		case len(configFlags) > 0 && stepConfig(flags, name, frameSizes, seconds) == nil:
			t.Errorf("%s: %q sets %v, which the CLI does not pass to %s",
				example.source, example.command, configFlags, name)
		}
	}
}

// TestHelpExamplesRunAsWritten holds every `stem test` example in the CLI and
// web UI help, and in the program's messages, to the real flag set and module registry. An example an
// operator copies must not fail with "Unknown test type" or "flag provided
// but not defined", nor pass a setting the CLI drops for that type (#1435).
func TestHelpExamplesRunAsWritten(t *testing.T) {
	goExamples := goHelpTestExamples()
	uiExamples := uiHelpTestExamples(t)
	if len(goExamples) == 0 || len(uiExamples) == 0 {
		t.Fatalf("found %d CLI and %d UI help examples; the extraction is broken, not the docs",
			len(goExamples), len(uiExamples))
	}

	for _, example := range append(goExamples, uiExamples...) {
		checkHelpExample(t, example)
	}
	for _, example := range printedCommands(t) {
		if strings.HasPrefix(example.command, "stem test ") {
			checkHelpExample(t, example)
		}
	}
}

// stepSetting returns the value `stem test -t testType args...` sends for
// setting, a "block.field" path in the step's config, and whether the step
// carries it at all.
func stepSetting(testType, setting string, args ...string) (any, bool, error) {
	flags, err := parseTestFlags(append([]string{"-i", "eth0", "--peer", "192.0.2.10", "-t", testType}, args...))
	if err != nil {
		return nil, false, err
	}
	seconds, err := validateDuration(flags.duration)
	if err != nil {
		return nil, false, err
	}
	data, err := json.Marshal(stepConfig(flags, testType, parseFrameSizes(flags.frameSizes), seconds))
	if err != nil {
		return nil, false, err
	}
	var blocks map[string]map[string]any
	if err = json.Unmarshal(data, &blocks); err != nil {
		return nil, false, err
	}
	block, field, _ := strings.Cut(setting, ".")
	value, ok := blocks[block][field]
	return value, ok, nil
}

// daemonDefault is what the daemon, which knows the link, puts in for a setting that the CLI leaves out.
func daemonDefault(testType, setting string) (any, bool) {
	cfg := &modtypes.TestConfig{FrameSize: api.UsualFrameSize(testType)}
	switch setting {
	case "y1564.cir":
		return servicetest.DefaultCIR(cfg), true
	case "twoWay.upMbps", "twoWay.downMbps":
		return certify.BuildTwoWayTest(cfg).Asked[twoway.Up].Mbps, true
	case "twoWay.frameSize":
		return float64(cfg.FrameSize), true
	default:
		return nil, false
	}
}

// TestHelpParameterFlagsSetTheirSetting holds every Parameters row that names
// a `stem test` flag to what the flag does: the CLI defines it, passes it to
// the topic's test type, sets the row's setting with it, and sends the row's
// default when the flag is not given (#1581).
func TestHelpParameterFlagsSetTheirSetting(t *testing.T) {
	checked := 0
	for id, topic := range help.GetAllTests() {
		for _, p := range topic.Parameters {
			if p.Flag == "" {
				continue
			}
			checked++
			source := "help topic " + id + " " + p.Name
			unset, _, err := stepSetting(id, p.Setting)
			if err != nil {
				t.Fatalf("%s: a run with no flags fails: %v", source, err)
			}
			set, ok, err := stepSetting(id, p.Setting, p.Flag+"="+p.Example)
			switch {
			case err != nil:
				t.Errorf("%s: %s %s does not parse: %v", source, p.Flag, p.Example, err)
				continue
			case !ok:
				t.Errorf("%s: the CLI does not send %s to %s", source, p.Setting, id)
				continue
			case reflect.DeepEqual(set, unset):
				t.Errorf("%s: %s %s leaves %s at %v", source, p.Flag, p.Example, p.Setting, unset)
			}
			if daemons, known := daemonDefault(id, p.Setting); known {
				unset = daemons
			}
			def, _, err := stepSetting(id, p.Setting, p.Flag+"="+p.Default)
			if err != nil || !reflect.DeepEqual(def, unset) {
				t.Errorf("%s: documented default %q, but the CLI sends %v", source, p.Default, unset)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no Parameters row names a flag; the extraction is broken, not the docs")
	}
}

// helpTopicIDs maps a help test id to where it appears.
type helpTopicIDs map[string]string

// addGo adds the CLI help's topic keys, IDs, See Also links and category
// lists.
func (ids helpTopicIDs) addGo() {
	for key, topic := range help.GetAllTests() {
		ids[key] = "help topic key"
		ids[topic.ID] = "help topic " + key + " ID"
		for _, related := range topic.SeeAlso {
			ids[related] = "help topic " + key + " SeeAlso"
		}
	}
	for catID, cat := range help.GetAllCategories() {
		for _, id := range cat.Tests {
			ids[id] = "help category " + catID
		}
	}
}

var (
	uiTopicRe  = regexp.MustCompile(`(?m)^  (\w+): \{|\bid: '(\w+)'`)
	uiListRe   = regexp.MustCompile(`(?:seeAlso|tests): \[([^\]]*)\]`)
	uiQuotedRe = regexp.MustCompile(`'([^']*)'`)
)

// addUI adds the web UI help's topic keys, ids, See Also links and category
// lists. URLs in See Also are links, not topics.
func (ids helpTopicIDs) addUI(t *testing.T) {
	t.Helper()

	topicFiles, err := filepath.Glob(filepath.Join(uiHelpDir, "tests", "*.ts"))
	if err != nil {
		t.Fatal(err)
	}
	categories := filepath.Join(uiHelpDir, "categories.ts")
	for _, file := range append(topicFiles, categories) {
		data, readErr := os.ReadFile(file)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if file != categories {
			for _, m := range uiTopicRe.FindAllStringSubmatch(string(data), -1) {
				ids[m[1]+m[2]] = file
			}
		}
		for _, list := range uiListRe.FindAllStringSubmatch(string(data), -1) {
			for _, q := range uiQuotedRe.FindAllStringSubmatch(list[1], -1) {
				if !strings.HasPrefix(q[1], "http") {
					ids[q[1]] = file
				}
			}
		}
	}
}

// addLocales adds the help locales' per-test keys.
func (ids helpTopicIDs) addLocales(t *testing.T) {
	t.Helper()

	for _, locale := range []string{"en", "es"} {
		file := filepath.Join("../../internal/i18n/locales", locale, "help.json")
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Tests map[string]json.RawMessage `json:"tests"`
		}
		if err = json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		for key := range doc.Tests {
			if key != "intro" {
				ids[key] = file
			}
		}
	}
}

// TestHelpTopicsAreTestTypes holds every help topic id to the module
// registry, so an operator who reads a topic id as a test name can pass it to
// `stem test -t` (#1745).
func TestHelpTopicsAreTestTypes(t *testing.T) {
	ids := helpTopicIDs{}
	ids.addGo()
	ids.addUI(t)
	ids.addLocales(t)
	if len(ids) < len(help.GetAllTests()) {
		t.Fatalf("found %d help topic ids; the extraction is broken, not the docs", len(ids))
	}
	for id, source := range ids {
		if services.GetModuleForTest(id) == nil {
			t.Errorf("%s: help topic %q is not a test type any module registers", source, id)
		}
	}
}
