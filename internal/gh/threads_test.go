package gh

import "testing"

func TestParseThreads(t *testing.T) {
	out := []byte(`{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[
	 {"id":"T1","isResolved":true,"isOutdated":true,"path":"a.go","line":null,"startLine":null,"originalLine":40,"originalStartLine":null,"diffSide":"RIGHT",
	  "comments":{"nodes":[{"url":"u1","body":"fix this","createdAt":"2026-01-02T03:04:05Z","author":{"login":"me"}},
	                       {"url":"u2","body":"done","createdAt":"2026-01-03T03:04:05Z","author":null}]}},
	 {"id":"T2","isResolved":false,"isOutdated":false,"path":"b.go","line":7,"startLine":5,"originalLine":9,"originalStartLine":3,"diffSide":"LEFT",
	  "comments":{"nodes":[]}}
	]}}}}}`)
	ts, err := parseThreads(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(ts) != 1 { // a thread with no comments is skipped
		t.Fatalf("got %d threads", len(ts))
	}
	th := ts[0]
	if !th.Resolved || !th.Outdated || th.Line != 40 || th.Side != "RIGHT" || len(th.Comments) != 2 {
		t.Fatalf("bad thread: %+v", th)
	}
	if th.Comments[1].Author != "ghost" || th.Comments[0].Author != "me" {
		t.Fatalf("bad authors: %+v", th.Comments)
	}
}
