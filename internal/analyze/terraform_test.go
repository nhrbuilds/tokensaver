package analyze

import (
	"strings"
	"testing"
)

const tfValidateJSON = `{
  "format_version": "1.0",
  "valid": false,
  "error_count": 2,
  "warning_count": 1,
  "diagnostics": [
    {
      "severity": "error",
      "summary": "Invalid operand",
      "detail": "Unsuitable value for right operand: a number is required.",
      "range": {"filename": "main.tf", "start": {"line": 10, "column": 17, "byte": 137}}
    },
    {
      "severity": "error",
      "summary": "Missing required provider",
      "detail": "This configuration requires provider registry.terraform.io/hashicorp/aws,\nbut that provider isn't available.",
      "range": {"filename": "main.tf", "start": {"line": 1, "column": 1, "byte": 0}}
    },
    {
      "severity": "warning",
      "summary": "Deprecated interpolation-only expression",
      "detail": "Use of interpolation-only expressions is deprecated.",
      "range": {"filename": "vars.tf", "start": {"line": 4, "column": 20, "byte": 80}}
    }
  ]
}`

func TestReduceTerraformValidateKeepsEveryDiagnostic(t *testing.T) {
	res := ReduceForTest("terraform-validate", []byte(tfValidateJSON))
	for _, needle := range []string{
		"main.tf:10:17: Invalid operand",
		"Unsuitable value for right operand: a number is required.",
		"main.tf:1:1: Missing required provider",
		"vars.tf:4:20: Deprecated interpolation-only expression",
		"2 error(s), 1 warning(s)",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("terraform validate summary dropped %q:\n%s", needle, res.Text)
		}
	}
}

func TestReduceTerraformValidateRejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", `{"foo":1}`, `[]`} {
		if r := ReduceForTest("terraform-validate", []byte(in)); r.Text != "" {
			t.Fatalf("foreign terraform input claimed: %q", r.Text)
		}
	}
	// A valid configuration reads as such instead of as the document.
	valid := `{"format_version":"1.0","valid":true,"error_count":0,"warning_count":0,"diagnostics":[]}`
	if r := ReduceForTest("terraform-validate", []byte(valid)); r.Text != "terraform validate: no problems" {
		t.Fatalf("valid config: %q", r.Text)
	}
}

func TestPlanTerraformValidate(t *testing.T) {
	p, ok := Analyze([]string{"terraform", "validate"})
	if !ok || p.Name != "terraform-validate" {
		t.Fatalf("terraform validate plan: %v %q", ok, p.Name)
	}
	if strings.Join(p.Argv, " ") != "terraform validate -json" {
		t.Fatalf("validate must request -json, got %q", p.Argv)
	}
	if _, ok := Analyze([]string{"terraform", "validate", "-json"}); ok {
		t.Fatal("an existing -json must be honored, not summarized")
	}
	// -json follows the subcommand even behind a leading global flag.
	if p, ok := Analyze([]string{"terraform", "-chdir=mod", "validate"}); !ok || strings.Join(p.Argv, " ") != "terraform -chdir=mod validate -json" {
		t.Fatalf("-json must follow the subcommand: %v %q", ok, p.Argv)
	}
	// plan is left to the shipped filter, not claimed by the analyzer.
	if _, ok := Analyze([]string{"terraform", "plan"}); ok {
		t.Fatal("terraform plan must not be claimed by this analyzer")
	}
}
