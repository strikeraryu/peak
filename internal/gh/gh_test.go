package gh

import "testing"

func TestCICounts(t *testing.T) {
	st := Status{Checks: []Check{
		{Status: "COMPLETED", Conclusion: "SUCCESS"},
		{Status: "COMPLETED", Conclusion: "SKIPPED"},
		{Status: "COMPLETED", Conclusion: "FAILURE"},
		{Status: "IN_PROGRESS"},
		{Status: "QUEUED"},
		{State: "SUCCESS"},
		{State: "PENDING"},
		{State: "ERROR"},
	}}
	p, f, r := st.CICounts()
	if p != 3 || f != 2 || r != 3 {
		t.Fatalf("passed %d failed %d running %d", p, f, r)
	}
}
