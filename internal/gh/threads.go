package gh

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// ThreadComment is one comment in a review thread on GitHub.
type ThreadComment struct {
	URL       string
	Author    string
	Body      string
	CreatedAt time.Time
}

// Thread is a PR review thread as GitHub has it: the first comment and its
// replies, and whether it's resolved.
type Thread struct {
	ID        string
	Resolved  bool
	Outdated  bool
	Path      string
	Line      int // the line now, or the original line when outdated
	StartLine int
	Side      string // RIGHT or LEFT
	Comments  []ThreadComment
}

const threadsQuery = `query($owner:String!,$name:String!,$number:Int!){
  repository(owner:$owner,name:$name){
    pullRequest(number:$number){
      reviewThreads(first:100){
        nodes{
          id isResolved isOutdated path line startLine originalLine originalStartLine diffSide
          comments(first:50){ nodes{ url body createdAt author{login} } }
        }
      }
    }
  }
}`

// ReviewThreads reads the PR's review threads. It only reads.
func ReviewThreads(ctx context.Context, ref PRRef) ([]Thread, error) {
	out, err := run(ctx, "", nil, "gh", "api", "graphql",
		"-f", "query="+threadsQuery,
		"-F", "owner="+ref.Owner, "-F", "name="+ref.Name, "-F", fmt.Sprintf("number=%d", ref.Number))
	if err != nil {
		return nil, err
	}
	return parseThreads(out)
}

func parseThreads(out []byte) ([]Thread, error) {
	var resp struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					ReviewThreads struct {
						Nodes []struct {
							ID                string `json:"id"`
							IsResolved        bool   `json:"isResolved"`
							IsOutdated        bool   `json:"isOutdated"`
							Path              string `json:"path"`
							Line              *int   `json:"line"`
							StartLine         *int   `json:"startLine"`
							OriginalLine      *int   `json:"originalLine"`
							OriginalStartLine *int   `json:"originalStartLine"`
							DiffSide          string `json:"diffSide"`
							Comments          struct {
								Nodes []struct {
									URL       string    `json:"url"`
									Body      string    `json:"body"`
									CreatedAt time.Time `json:"createdAt"`
									Author    *struct {
										Login string `json:"login"`
									} `json:"author"`
								} `json:"nodes"`
							} `json:"comments"`
						} `json:"nodes"`
					} `json:"reviewThreads"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, err
	}
	num := func(a, b *int) int {
		if a != nil {
			return *a
		}
		if b != nil {
			return *b
		}
		return 0
	}
	var ts []Thread
	for _, n := range resp.Data.Repository.PullRequest.ReviewThreads.Nodes {
		t := Thread{
			ID: n.ID, Resolved: n.IsResolved, Outdated: n.IsOutdated, Path: n.Path, Side: n.DiffSide,
			Line: num(n.Line, n.OriginalLine), StartLine: num(n.StartLine, n.OriginalStartLine),
		}
		if t.Side == "" {
			t.Side = "RIGHT"
		}
		for _, c := range n.Comments.Nodes {
			tc := ThreadComment{URL: c.URL, Body: c.Body, CreatedAt: c.CreatedAt, Author: "ghost"}
			if c.Author != nil {
				tc.Author = c.Author.Login
			}
			t.Comments = append(t.Comments, tc)
		}
		if len(t.Comments) > 0 {
			ts = append(ts, t)
		}
	}
	return ts, nil
}
