package main

import "testing"

func find(name string) spec {
	for _, s := range specs {
		if s.name == name {
			return s
		}
	}
	panic(name)
}

func TestBuild(t *testing.T) {
	r := map[string]any{"owner": "a", "repo": "b"}
	with := func(kv ...any) map[string]any {
		m := map[string]any{"owner": "a", "repo": "b"}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	for _, tc := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"get_repo", r, "/repos/a/b"},
		{"get_issue", with("index", float64(1234567)), "/repos/a/b/issues/1234567"},
		{"list_issues", with("page", float64(2)), "/repos/a/b/issues?type=issues&page=2"},
		{"list_commits", with("ref", "x/y"), "/repos/a/b/commits?sha=x%2Fy"},
		{"get_file_contents", with("path", "d/e f"), "/repos/a/b/contents/d/e%20f"},
		{"search_repos", map[string]any{"query": "a&b"}, "/repos/search?q=a%26b"},
	} {
		got, _, err := build(find(tc.tool), tc.args)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q %v, want %q", tc.tool, got, err, tc.want)
		}
	}
	if _, _, err := build(find("get_file_contents"), with("path", "../../x")); err == nil {
		t.Error("traversal accepted")
	}
	if _, _, err := build(find("edit_issue"), with("index", float64(1))); err == nil {
		t.Error("empty patch accepted")
	}
	if _, _, err := build(find("get_repo"), map[string]any{"owner": "a"}); err == nil {
		t.Error("missing argument accepted")
	}
}

func TestMergeBody(t *testing.T) {
	_, body, err := build(find("merge_pull"), map[string]any{"owner": "a", "repo": "b", "index": float64(3), "delete_branch": true})
	if err != nil || body["Do"] != "merge" || body["delete_branch_after_merge"] != true {
		t.Errorf("merge body: %v %v", body, err)
	}
}
