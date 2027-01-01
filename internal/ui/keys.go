package ui

import "strings"

// Action is a named command. Keys map to actions; the config can override
// the keys for any action.
type Action string

const (
	aQuit         Action = "quit"
	aHelp         Action = "help"
	aSummary      Action = "summary"
	aStream       Action = "all_files"
	aCommits      Action = "commits"
	aOnlyCommit   Action = "only_commit"
	aFocus        Action = "focus"
	aWiden        Action = "widen"
	aLayout       Action = "diff_layout"
	aReviewed     Action = "reviewed"
	aUndoReview   Action = "undo_reviewed"
	aWatch        Action = "watch"
	aToggleView   Action = "toggle_view"
	aRewatch      Action = "rewatch"
	aAsk          Action = "ask"
	aComments     Action = "comments"
	aToggleAgent  Action = "toggle_agent_panel"
	aToggleExpl   Action = "toggle_explorer"
	aFocusDiff    Action = "focus_diff"
	aMaximize     Action = "maximize"
	aFilters      Action = "filters"
	aCopyPath     Action = "copy_path"
	aCopyPathLine Action = "copy_path_line"
	aDown         Action = "down"
	aUp           Action = "up"
	aLeft         Action = "left"
	aRight        Action = "right"
	aNextPane     Action = "next_pane"
	aPrevPane     Action = "prev_pane"
	aPageDown     Action = "page_down"
	aPageUp       Action = "page_up"
	aTop          Action = "top"
	aBottom       Action = "bottom"
	aSearch       Action = "search"
	aNextMatch    Action = "next_match"
	aPrevMatch    Action = "prev_match"
	aNextFile     Action = "next_file"
	aPrevFile     Action = "prev_file"
	aNextHunk     Action = "next_hunk"
	aPrevHunk     Action = "prev_hunk"
	aFold         Action = "fold"
	aSelect       Action = "select"
	aExpand       Action = "expand_context"
	aComment      Action = "new_comment"
	aVisual       Action = "visual_select"
	aRefresh      Action = "refresh_pr"
	aSubmit       Action = "submit_review"
	aToComment    Action = "answer_to_comment"
	aEdit         Action = "edit"
	aRewrite      Action = "rewrite"
	aApprove      Action = "approve"
	aDismiss      Action = "dismiss"
	aRestore      Action = "restore"
	aReject       Action = "reject"
	aRelocate     Action = "relocate"
	aFoldDir      Action = "fold_dir"
	aFoldAll      Action = "fold_all"
	aCancel       Action = "stop_agent"
	aChatInput    Action = "chat_input"
	aCopyMessage  Action = "copy_message"
	aScrollDown   Action = "scroll_down"
	aScrollUp     Action = "scroll_up"
	aDelete       Action = "delete"
	aRepoAccess   Action = "toggle_repo_access"
	aOpenPR       Action = "open_pr"
	aRetry        Action = "retry"
	aFiltersOff   Action = "toggle_filters"
	aSessions     Action = "sessions"
)

type binding struct {
	action Action
	keys   []string
	help   string
	group  string
}

var defaultBindings = []binding{
	{aStream, []string{"1"}, "the Diff page (in Explore: files by folder)", "View"},
	{aCommits, []string{"2"}, "the Commits page: the changes since a commit, or one commit's (in Explore: files in review order)", "View"},
	{aSummary, []string{"3"}, "the Assist Summary page", "View"},
	{aOnlyCommit, []string{"s"}, "only this commit's changes (Commits page)", "View"},
	{aFocus, []string{"f"}, "focus folder / file", "View"},
	{aWiden, []string{"esc"}, "widen scope one level", "View"},
	{aLayout, []string{"d"}, "unified / side-by-side", "View"},
	{aToggleView, []string{"t"}, "switch a file between the full PR diff and what is new: since you watched it (Watch), or the chosen commits", "View"},
	{aFilters, []string{"F"}, "noise filters (choose)", "View"},
	{aFiltersOff, []string{"X"}, "filters on / off", "View"},
	{aToggleExpl, []string{"E"}, "go to Explore (again: hide it)", "Panels"},
	{aFocusDiff, []string{"D"}, "go to the Diff (again: maximize / restore it)", "Panels"},
	{aToggleAgent, []string{"A"}, "go to the Agent chat (again: hide it)", "Panels"},
	{aComments, []string{"S"}, "Staged Comments (open / back)", "Panels"},
	{aMaximize, []string{"z"}, "maximize focused panel", "Panels"},
	{aNextPane, []string{"tab"}, "next panel", "Panels"},
	{aPrevPane, []string{"shift+tab"}, "previous panel", "Panels"},
	{aLeft, []string{"h", "left"}, "panel left", "Move"},
	{aRight, []string{"l", "right"}, "panel right", "Move"},
	{aFoldDir, []string{"z"}, "fold / unfold folder (Explore)", "Move"},
	{aFoldAll, []string{"Z"}, "fold / unfold all folders (Explore)", "Move"},
	{aDown, []string{"j", "down"}, "down", "Move"},
	{aUp, []string{"k", "up"}, "up", "Move"},
	{aPageDown, []string{"ctrl+d", "pgdown"}, "half page down", "Move"},
	{aPageUp, []string{"ctrl+u", "pgup"}, "half page up", "Move"},
	{aTop, []string{"g", "home"}, "top", "Move"},
	{aBottom, []string{"G", "end"}, "bottom", "Move"},
	{aNextFile, []string{"]"}, "next file", "Move"},
	{aPrevFile, []string{"["}, "previous file", "Move"},
	{aNextHunk, []string{"n", "}"}, "next hunk", "Move"},
	{aPrevHunk, []string{"N", "{"}, "previous hunk", "Move"},
	{aSearch, []string{"/"}, "search: in the Diff, lines · in Explore, filter files", "Move"},
	{aNextMatch, []string{"n"}, "next search match (Diff, while searching)", "Move"},
	{aPrevMatch, []string{"N"}, "previous search match (Diff, while searching)", "Move"},
	{aScrollDown, []string{"J", "ctrl+e"}, "scroll answer / detail down", "Move"},
	{aScrollUp, []string{"K", "ctrl+y"}, "scroll answer / detail up", "Move"},
	{aSelect, []string{"enter"}, "open / jump", "Move"},
	{aReviewed, []string{"r"}, "mark reviewed (toggle)", "Review"},
	{aWatch, []string{"w"}, "move to Watch: checked, expected to change (toggle)", "Review"},
	{aRewatch, []string{"W"}, "re-watch from now: a Watch file's changes count from the latest commit", "Review"},
	{aUndoReview, []string{"u"}, "undo the last r / w (again: the one before)", "Review"},
	{aFold, []string{" "}, "fold / unfold file", "Review"},
	{aExpand, []string{"e"}, "show more code: on a ⋯ row, below it · on a hunk's @@ row, above it", "Review"},
	{aCopyPath, []string{"y"}, "copy relative path", "Review"},
	{aCopyPathLine, []string{"Y"}, "copy menu: path:line, checkout path, GitHub links, code", "Review"},
	{aVisual, []string{"v"}, "select a line range", "Review"},
	{aComment, []string{"m"}, "write a comment here", "Review"},
	{aRefresh, []string{"R"}, "refresh PR (new commits)", "Review"},
	{aAsk, []string{"a"}, "ask with @ref to the file / lines / folder", "Agent"},
	{aChatInput, []string{"i"}, "type a message in the chat", "Agent"},
	{aToComment, []string{"C"}, "turn the answer into comments", "Agent"},
	{aCopyMessage, []string{"Y"}, "copy the agent's message (chat panel)", "Agent"},
	{aRetry, []string{"r"}, "retry a failed / stopped message (chat)", "Agent"},
	{aCancel, []string{"ctrl+x"}, "cancel the last request (waiting: removed · running: stopped) · in the Agent chat, esc twice also stops it", "Agent"},
	{aRepoAccess, []string{"ctrl+r"}, "toggle agent repo access", "Agent"},
	{aEdit, []string{"e"}, "edit comment", "Comments"},
	{aRewrite, []string{"R"}, "ask agent to rewrite", "Comments"},
	{aApprove, []string{"y"}, "approve / accept rewrite", "Comments"},
	{aReject, []string{"n"}, "reject rewrite", "Comments"},
	{aDismiss, []string{"d"}, "dismiss / delete", "Comments"},
	{aRestore, []string{"u"}, "restore dismissed", "Comments"},
	{aRelocate, []string{"L"}, "move comment to diff cursor", "Comments"},
	{aSubmit, []string{"P"}, "submit review: comment, approve or request changes", "Comments"},
	{aOpenPR, []string{"o"}, "open the PR in the browser", "General"},
	{aSessions, []string{"ctrl+o"}, "back to session picker", "General"},
	{aHelp, []string{"?"}, "help", "General"},
	{aQuit, []string{"q", "ctrl+c"}, "quit (state is saved)", "General"},
}

// keymap resolves keys to actions. A key can map to several actions; the
// active panel decides which one applies.
type keymap struct {
	byKey    map[string][]Action
	byAction map[Action][]string
	help     map[Action]string
}

func newKeymap(overrides map[string][]string) *keymap {
	km := &keymap{byKey: map[string][]Action{}, byAction: map[Action][]string{}, help: map[Action]string{}}
	for _, b := range defaultBindings {
		keys := b.keys
		if o, ok := overrides[string(b.action)]; ok && len(o) > 0 {
			keys = o
		}
		km.byAction[b.action] = keys
		km.help[b.action] = b.help
		for _, k := range keys {
			km.byKey[k] = append(km.byKey[k], b.action)
		}
	}
	return km
}

// is reports whether key is bound to action.
func (km *keymap) is(key string, a Action) bool {
	for _, x := range km.byKey[key] {
		if x == a {
			return true
		}
	}
	return false
}

// key returns the primary key for an action, formatted for display.
func (km *keymap) key(a Action) string {
	ks := km.byAction[a]
	if len(ks) == 0 {
		return "?"
	}
	return displayKey(ks[0])
}

func displayKey(k string) string {
	switch k {
	case " ":
		return "space"
	case "esc":
		return "esc"
	}
	return strings.ReplaceAll(k, "ctrl+", "^")
}

// pair shows two actions' keys together, e.g. "j/k".
func (km *keymap) pair(a, b Action) string { return km.key(a) + "/" + km.key(b) }

// hints renders "key label" pairs; a key is an Action or an already
// formatted string (from pair).
func (km *keymap) hints(pairs ...any) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		var k string
		switch v := pairs[i].(type) {
		case Action:
			k = km.key(v)
		case string:
			k = v
		}
		parts = append(parts, sKey.Render(k)+" "+sDim.Render(pairs[i+1].(string)))
	}
	return strings.Join(parts, "  ")
}

// hint renders "key label" pairs for the hint bar.
