package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// field is a tool argument. A trailing "!" on kind marks it required.
type field struct{ name, kind, desc string }

var (
	owner  = field{"owner", "string!", "Repository owner (user or org)"}
	repo   = field{"repo", "string!", "Repository name"}
	page   = field{"page", "integer", "Page number (default 1)"}
	limit  = field{"limit", "integer", "Results per page (default 20)"}
	state  = field{"state", "string", "open, closed, or all (default open)"}
	number = field{"index", "integer!", "Issue or PR number"}
	gitRef = field{"ref", "string", "Branch, tag, or commit SHA"}
)

// spec maps a tool to one API call. {name} in path is filled from an argument,
// query lists arguments sent as parameters and body those sent as JSON.
type spec struct {
	name, desc, method, path string
	fields                   []field
	query, body              []string
}

var (
	paged    = []string{"page", "limit"}
	repoPath = "/repos/{owner}/{repo}"
)

var specs = []spec{
	{"list_repos", "List repositories owned by a user or organization", "GET", "/users/{owner}/repos",
		[]field{{"owner", "string!", "Username or org name"}, page, limit}, paged, nil},
	{"search_repos", "Search repositories by keyword", "GET", "/repos/search",
		[]field{{"query", "string!", "Search keywords"}, page, limit}, []string{"query:q", "page", "limit"}, nil},
	{"get_repo", "Get a repository", "GET", repoPath, []field{owner, repo}, nil, nil},
	{"list_issues", "List issues in a repository", "GET", repoPath + "/issues?type=issues",
		[]field{owner, repo, state, page, limit}, []string{"state", "page", "limit"}, nil},
	{"get_issue", "Get an issue", "GET", repoPath + "/issues/{index}", []field{owner, repo, number}, nil, nil},
	{"create_issue", "Create an issue", "POST", repoPath + "/issues",
		[]field{owner, repo, {"title", "string!", "Issue title"}, {"body", "string", "Issue body"}},
		nil, []string{"title", "body"}},
	{"edit_issue", "Edit an issue's title, body, or state", "PATCH", repoPath + "/issues/{index}",
		[]field{owner, repo, number, {"title", "string", "New title"}, {"body", "string", "New body"}, {"state", "string", "open or closed"}},
		nil, []string{"title", "body", "state"}},
	{"comment_issue", "Comment on an issue or pull request", "POST", repoPath + "/issues/{index}/comments",
		[]field{owner, repo, number, {"body", "string!", "Comment text"}}, nil, []string{"body"}},
	{"list_pulls", "List pull requests", "GET", repoPath + "/pulls",
		[]field{owner, repo, state, page, limit}, []string{"state", "page", "limit"}, nil},
	{"get_pull", "Get a pull request", "GET", repoPath + "/pulls/{index}", []field{owner, repo, number}, nil, nil},
	{"create_pull", "Open a pull request", "POST", repoPath + "/pulls",
		[]field{owner, repo, {"title", "string!", "PR title"}, {"head", "string!", "Source branch"}, {"base", "string!", "Target branch"}, {"body", "string", "PR description"}},
		nil, []string{"title", "head", "base", "body"}},
	{"edit_pull", "Edit a pull request's title, body, target branch, or state (does not merge)", "PATCH", repoPath + "/pulls/{index}",
		[]field{owner, repo, number, {"title", "string", "New title"}, {"body", "string", "New body"}, {"base", "string", "New target branch"}, {"state", "string", "open or closed"}},
		nil, []string{"title", "body", "base", "state"}},
	{"merge_pull", "Merge a pull request", "POST", repoPath + "/pulls/{index}/merge",
		[]field{owner, repo, number,
			{"style", "string", "merge, rebase, rebase-merge, squash, or fast-forward-only (default merge)"},
			{"title", "string", "Merge commit title"}, {"message", "string", "Merge commit message"},
			{"delete_branch", "boolean", "Delete the head branch after merging (default false)"}},
		nil, []string{"style:Do", "title:MergeTitleField", "message:MergeMessageField", "delete_branch:delete_branch_after_merge"}},
	{"list_pull_files", "List files changed by a pull request", "GET", repoPath + "/pulls/{index}/files",
		[]field{owner, repo, number, page, limit}, paged, nil},
	{"list_branches", "List branches", "GET", repoPath + "/branches", []field{owner, repo, page, limit}, paged, nil},
	{"get_file_contents", "Get a file's metadata and base64 content", "GET", repoPath + "/contents/{path}",
		[]field{owner, repo, {"path", "string!", "File path within the repo"}, gitRef}, []string{"ref"}, nil},
	{"list_commits", "List recent commits", "GET", repoPath + "/commits",
		[]field{owner, repo, gitRef, page, limit}, []string{"ref:sha", "page", "limit"}, nil},
	{"get_commit_status", "Get the combined CI status for a ref", "GET", repoPath + "/commits/{ref}/status",
		[]field{owner, repo, {"ref", "string!", "Branch, tag, or commit SHA"}}, nil, nil},
	{"list_labels", "List labels", "GET", repoPath + "/labels", []field{owner, repo, page, limit}, paged, nil},
	{"list_milestones", "List milestones", "GET", repoPath + "/milestones",
		[]field{owner, repo, state, page, limit}, []string{"state", "page", "limit"}, nil},
	{"whoami", "Get the authenticated user", "GET", "/user", nil, nil, nil},
	{"list_my_orgs", "List the authenticated user's organizations", "GET", "/user/orgs", nil, nil, nil},
}

func text(v any) string {
	if f, ok := v.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// escape encodes a path value, keeping the slashes of a file path.
func escape(name, value string) (string, error) {
	parts := []string{value}
	if name == "path" {
		parts = strings.Split(value, "/")
	}
	for i, p := range parts {
		if p == "." || p == ".." {
			return "", fmt.Errorf("invalid %s", name)
		}
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/"), nil
}

// build turns arguments into the request path and JSON body.
func build(s spec, args map[string]any) (string, map[string]any, error) {
	path := s.path
	for _, f := range s.fields {
		v, ok := args[f.name]
		if strings.HasSuffix(f.kind, "!") && (!ok || v == nil) {
			return "", nil, fmt.Errorf("missing required argument %q", f.name)
		}
		if strings.Contains(path, "{"+f.name+"}") {
			e, err := escape(f.name, text(v))
			if err != nil {
				return "", nil, err
			}
			path = strings.ReplaceAll(path, "{"+f.name+"}", e)
		}
	}
	q := url.Values{}
	for _, entry := range s.query {
		arg, param, renamed := strings.Cut(entry, ":")
		if !renamed {
			param = arg
		}
		if v, ok := args[arg]; ok && v != nil {
			q.Set(param, text(v))
		}
	}
	if len(q) > 0 {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		path += sep + q.Encode()
	}
	if s.body == nil {
		return path, nil, nil
	}
	body := map[string]any{}
	for _, entry := range s.body {
		arg, key, renamed := strings.Cut(entry, ":")
		if !renamed {
			key = arg
		}
		if v, ok := args[arg]; ok && v != nil {
			body[key] = v
		}
	}
	if _, ok := body["Do"]; !ok && s.name == "merge_pull" {
		body["Do"] = "merge"
	}
	if s.method == http.MethodPatch && len(body) == 0 {
		return "", nil, errors.New("provide at least one field to change")
	}
	return path, body, nil
}

func addTools(s *server.MCPServer, c *client) {
	addRepoTools(s, c)
	for _, sp := range specs {
		opts := []mcp.ToolOption{mcp.WithDescription(sp.desc)}
		for _, f := range sp.fields {
			p := []mcp.PropertyOption{mcp.Description(f.desc)}
			kind, required := strings.CutSuffix(f.kind, "!")
			if required {
				p = append(p, mcp.Required())
			}
			switch kind {
			case "integer":
				opts = append(opts, mcp.WithInteger(f.name, p...))
			case "boolean":
				opts = append(opts, mcp.WithBoolean(f.name, p...))
			default:
				opts = append(opts, mcp.WithString(f.name, p...))
			}
		}
		s.AddTool(mcp.NewTool(sp.name, opts...), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			path, body, err := build(sp, req.GetArguments())
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			var payload any
			if body != nil {
				payload = body
			}
			out, err := c.do(ctx, sp.method, path, payload)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return mcp.NewToolResultText(out), nil
		})
	}
}
