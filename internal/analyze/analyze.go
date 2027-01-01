// Package analyze reduces the output of well-understood commands by parsing
// the structure of what they print, instead of sampling lines the way the
// generic condenser does. The difference matters for accuracy: a line sampler
// guesses which lines look important and can drop the one that is, while a
// grammar-aware analyzer knows that "--- PASS: X" is not a failure and that a
// "--- FAIL" block is, so it can drop the first with certainty and keep the
// second whole.
//
// An analyzer may rewrite the command, for example adding "go test -json" to
// get a machine-readable stream. When it does, the stream reconstructs the
// command's original output byte for byte, so the analyzer can always fall
// back to the complete text and the reader never sees the machine format.
//
// Every analyzer is total: it returns the reconstruction whenever it has one,
// and the caller treats an empty Result as "not recognized" and falls through
// to the lossless generic path. Accuracy can therefore never be worse than
// running the command unfiltered.
package analyze

import (
	"os"
	"sort"
	"strings"
)

// Result is one analyzer's view of a command's output.
type Result struct {
	// Text is the reduced view. Empty means the analyzer did not recognize the
	// output, and the caller must fall through to the lossless generic path.
	Text string
	// Full is the complete output to keep for recall, when the analyzer can
	// reconstruct the command's own text from a machine-readable stream (as
	// the go test analyzer does). Empty means the caller keeps the command's
	// captured bytes instead, which is always a safe superset.
	Full string
	// Cut reports that Text omits content present in Full, so the caller must
	// disclose a way back to the full output.
	Cut bool
	// Clean reports that Text names no finding or failure. A caller whose
	// command failed anyway must show the failure by other means.
	Clean bool
	// NoFindings reports that the output is the tool's own report and it
	// holds nothing. A caller whose command failed shows the captured output.
	NoFindings bool
	// Complete lists every finding unfolded, for a reader who cannot recall
	// the report. Empty means Text already is complete.
	Complete string
}

// Reducer turns one command's captured output into a Result. It never fails
// the command: an unrecognized format yields an empty Original, not an error.
type Reducer func(raw []byte) Result

// ReportArg is the token an analyzer places in Plan.Argv to ask the caller for
// a temporary file path. The caller replaces it with a real path before
// running the command and reads that file afterwards.
const ReportArg = "%TOKENSAVER_REPORT%"

// Plan is the decision an analyzer made about one invocation.
type Plan struct {
	// Name identifies the analyzer, for tests and analytics.
	Name string
	// Argv is the effective command to run. An analyzer may add flags.
	Argv []string
	// ReportFile is true when Argv contains ReportArg and the command writes
	// its machine-readable report to that file. The caller then passes the
	// file's contents to Reduce instead of the captured output. A runner that
	// cannot share the console stream with its report needs this: vitest
	// overwrites a stdout report with its own "JSON report written to …"
	// banner, corrupting the bytes.
	ReportFile bool
	// Reduce parses the captured output, or the report file when ReportFile.
	Reduce Reducer
	// InDir, when set, returns Reduce for a command run in dir rather than in
	// this process's working directory: the reducer checks files there.
	InDir func(dir string) Reducer
}

// HasReportToken reports whether argv still carries ReportArg, so a caller can
// tell when a substitution is needed.
func HasReportToken(argv []string) bool {
	for _, a := range argv {
		if strings.Contains(a, ReportArg) {
			return true
		}
	}
	return false
}

// SubstituteReport returns argv with every instance of ReportArg replaced by
// path.
func SubstituteReport(argv []string, path string) []string {
	out := make([]string, len(argv))
	for i, a := range argv {
		out[i] = strings.ReplaceAll(a, ReportArg, path)
	}
	return out
}

// Rewriter recognizes one command family. argv already has leading assignments
// and wrappers such as env removed.
type Rewriter func(argv []string) (Plan, bool)

// rewriters is the ordered registry. A command is claimed by the first
// rewriter that recognizes it.
var rewriters = []Rewriter{
	planGoTest,
	planGoBuild,
	planJest,
	planVitest,
	planNpmTest,
	planNpmInstall,
	planNpmAudit,
	planPipList,
	planPipInstall,
	planPytest,
	planUnittest,
	planCargo,
	planRspec,
	planPhpunit,
	planDotnetTest,
	planCtest,
	planCC,
	planEslint,
	planRuff,
	planShellcheck,
	planTsc,
	planMake,
	planMaven,
	planGradle,
	planMypy,
	planStaticcheck,
	planGolangciLint,
	planGit,
	planGitDiff,
	planListing,
	planGrep,
	planFind,
	planFlake8,
	planPylint,
	planRubocop,
	planPrettier,
	planFileLister,
	planBuilder,
	planMarkdownlint,
	planHadolint,
	planYamllint,
	planStylelint,
	planMocha,
	planBandit,
	planBiome,
	planTerraform,
	planAnsible,
	planSwift,
	planDockerBuild,
	planDocker,
	planKubectl,
}

// Analyze returns the plan for argv, or ok=false when no analyzer claims it or
// analysis is switched off.
func Analyze(argv []string) (Plan, bool) {
	if disabled() || len(argv) == 0 {
		return Plan{}, false
	}
	for _, r := range rewriters {
		if p, ok := r(argv); ok {
			return p, true
		}
	}
	return Plan{}, false
}

// reducers maps a test-facing name to a reducer. Keeping the registry as a
// map lets the fixture harness enumerate the analyzers and prove each
// fixture family maps to a registered reducer.
var reducers = map[string]Reducer{
	"go-test":            reduceGoTestJSON,
	"go-build":           reduceGoBuild,
	"go-vet":             reduceGoVet,
	"jest":               reduceJestJSON,
	"vitest":             reduceJestJSON,
	"npm-test":           reduceNpmTest,
	"npm-install":        reduceNpmInstall,
	"pip-install":        reducePipInstall,
	"pytest":             reducePytest,
	"unittest":           reduceUnittest,
	"cargo-test":         reduceCargoTest,
	"cargo-build":        reduceCargoBuild,
	"rspec":              reduceRspecJSON,
	"phpunit":            reducePhpunitXML,
	"dotnet-test":        reduceDotnetTRX,
	"dotnet-build":       reduceDotnetBuild,
	"ctest":              reduceCtest,
	"cc":                 reduceCC,
	"eslint":             reduceEslint,
	"ruff":               reduceRuff,
	"shellcheck":         reduceShellcheck,
	"tsc":                reduceTsc,
	"make":               reduceMake,
	"maven":              reduceMaven,
	"gradle":             reduceGradle,
	"mypy":               reduceMypy,
	"staticcheck":        reduceStaticcheckText,
	"golangci-lint":      reduceGolangciLintJSON,
	"git-status":         reduceGitStatus,
	"git-log":            reduceGitLog,
	"git-diff":           reduceGitDiff,
	"ls-recursive":       reduceLsRecursive,
	"tree":               reduceTree,
	"grep":               reduceGrep,
	"find":               reduceFind,
	"fd":                 reduceFind,
	"flake8":             reduceFlake8,
	"pylint":             reducePylint,
	"pylint-json":        reducePylintJSON,
	"rubocop":            reduceRubocop,
	"rubocop-json":       reduceRubocopJSON,
	"prettier":           reducePrettier,
	"black":              reducePrettier,
	"isort":              reducePrettier,
	"cmake":              reduceBuilder,
	"ninja":              reduceBuilder,
	"markdownlint":       reduceMarkdownlint,
	"hadolint":           reduceHadolint,
	"yamllint":           reduceYamllint,
	"stylelint":          reduceStylelint,
	"mocha":              reduceMocha,
	"bandit":             reduceBandit,
	"biome":              reduceBiomeJSON,
	"terraform-validate": reduceTerraformValidate,
	"ansible":            reduceAnsible,
	"swift":              reduceSwift,
	"docker-build":       reduceDockerBuild,
	"docker-ps":          reduceDockerPs,
	"docker-images":      reduceDockerImages,
	"docker-logs":        reduceDockerLogs,
	"compose-ps":         reduceDockerPs,
	"compose-logs":       reduceDockerLogs,
	"kubectl-logs":       reduceKubectlLogs,
	"kubectl-describe":   reduceKubectlDescribe,
	"npm-audit":          reduceNpmAudit,
	"pip-list":           reducePipList,
}

// ReduceForTest runs a named analyzer's reducer directly. It exists so tests
// can drive one reducer without planning a command.
func ReduceForTest(name string, raw []byte) Result {
	if r, ok := reducers[name]; ok {
		return r(raw)
	}
	return Result{}
}

// ReducerNames returns the registered reducer names in sorted order.
func ReducerNames() []string {
	out := make([]string, 0, len(reducers))
	for name := range reducers {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// disabled reports the kill switch. TOKENSAVER_ANALYZE=off leaves every
// command on the generic path.
func disabled() bool {
	switch strings.ToLower(os.Getenv("TOKENSAVER_ANALYZE")) {
	case "off", "false", "0":
		return true
	}
	return false
}

// hasFlag reports whether argv already carries one of the named flags, in
// either the "-flag" or "-flag=value" spelling, so an analyzer never injects a
// flag the command already has.
func hasFlag(argv []string, names ...string) bool {
	for _, a := range argv {
		for _, n := range names {
			if a == n || strings.HasPrefix(a, n+"=") {
				return true
			}
		}
	}
	return false
}

// baseName is the command word without a directory or a Windows ".exe".
func baseName(arg string) string {
	if i := strings.LastIndexAny(arg, `/\`); i >= 0 {
		arg = arg[i+1:]
	}
	if len(arg) > 4 && strings.EqualFold(arg[len(arg)-4:], ".exe") {
		arg = arg[:len(arg)-4]
	}
	return arg
}
