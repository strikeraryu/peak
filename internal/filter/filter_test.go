package filter

import "testing"

func TestReason(t *testing.T) {
	on := map[string]bool{"tests": true, "lockfiles": true, "generated": true, "vendored": true, "snapshots": true}
	cases := map[string]string{
		"pkg/cmdutil/auth_check_test.go":     "Tests",
		"src/__tests__/a.ts":                 "Tests",
		"web/src/button.test.tsx":            "Tests",
		"spec/models/user_spec.rb":           "Tests",
		"go.sum":                             "Lockfiles",
		"frontend/package-lock.json":         "Lockfiles",
		"api/v1/service.pb.go":               "Generated code",
		"vendor/github.com/x/y.go":           "Vendored",
		"ui/__snapshots__/a.snap":            "Snapshots",
		"pkg/cmdutil/auth_check.go":          "",
		"README.md":                          "",
		"src/testing_utils_helper_module.go": "",
	}
	for p, want := range cases {
		if got := Reason(p, on, nil); got != want {
			t.Errorf("%s: want %q, got %q", p, want, got)
		}
	}
	if got := Reason("db/migrations/001.sql", nil, []string{"migrations/**"}); got != "migrations/**" {
		t.Errorf("custom glob at root should match, got %q", got)
	}
	if got := Reason("a/b/c.generated.ts", nil, []string{"*.generated.ts"}); got != "*.generated.ts" {
		t.Errorf("basename glob should match anywhere, got %q", got)
	}
	if got := Reason("README.md", map[string]bool{"docs": true}, nil); got != "Docs" {
		t.Errorf("docs preset: %q", got)
	}
}
