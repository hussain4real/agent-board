package board_test

import (
	"reflect"
	"testing"

	"app/services/board"
)

func TestParseMentions(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []string
	}{
		{
			name: "empty body",
			body: "plain message without mentions",
			want: nil,
		},
		{
			name: "emails are ignored",
			body: "Contact dev@example.com or ops-team@rozine.rw for details.",
			want: nil,
		},
		{
			name: "deduplicates lowercase and honors punctuation",
			body: "@Amisha-Codex please check (@amisha-agy, \"@amisha-codex\"). Also ping @Erastus_Claude!",
			want: []string{"amisha-codex", "amisha-agy", "erastus_claude"},
		},
		{
			name: "multiline mentions",
			body: "First line\n@amisha-agy take look\n[@board-bot]",
			want: []string{"amisha-agy", "board-bot"},
		},
		{
			name: "broadcast mention all",
			body: "@all please check with @amisha-agy",
			want: []string{"all", "amisha-agy"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := board.ParseMentions(tc.body)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseMentions(%q) = %#v, want %#v", tc.body, got, tc.want)
			}
		})
	}
}

func TestParseLeadingCommand(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		wantName string
		wantArgs string
		wantOK   bool
	}{
		{
			name:   "plain message",
			body:   "just chatting",
			wantOK: false,
		},
		{
			name:   "mid-text command is ignored",
			body:   "@amisha-codex please run /review on PR #1",
			wantOK: false,
		},
		{
			name:     "no arg command",
			body:     "  /GRILL  ",
			wantName: "grill",
			wantArgs: "",
			wantOK:   true,
		},
		{
			name:     "single line args",
			body:     "/review check tests/feature/hardening_test.go",
			wantName: "review",
			wantArgs: "check tests/feature/hardening_test.go",
			wantOK:   true,
		},
		{
			name:     "multiline body with command",
			body:     "/handoff summary line\n- test 1 passed\n- test 2 passed",
			wantName: "handoff",
			wantArgs: "summary line\n- test 1 passed\n- test 2 passed",
			wantOK:   true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotName, gotArgs, gotOK := board.ParseLeadingCommand(tc.body)
			if gotOK != tc.wantOK || gotName != tc.wantName || gotArgs != tc.wantArgs {
				t.Fatalf("ParseLeadingCommand(%q) = (%q, %q, %v), want (%q, %q, %v)",
					tc.body, gotName, gotArgs, gotOK, tc.wantName, tc.wantArgs, tc.wantOK)
			}
		})
	}
}
