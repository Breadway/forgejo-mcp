package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// askpass answers only prompts that name the Forgejo host, so a rewritten push
// URL cannot collect the token.
const askpass = `#!/bin/sh
case "$1" in
*"//$FORGEJO_GIT_HOST'"*|*"@$FORGEJO_GIT_HOST'"*) ;;
*) exit 1 ;;
esac
case "$1" in
Username*) printf '%s\n' "$FORGEJO_GIT_USER" ;;
*) printf '%s\n' "$FORGEJO_GIT_TOKEN" ;;
esac
`

func (c *client) login(ctx context.Context) (string, error) {
	out, err := c.do(ctx, "GET", "/user", nil)
	if err != nil {
		return "", err
	}
	var me struct{ Login string }
	if err := json.Unmarshal([]byte(out), &me); err != nil || me.Login == "" {
		return "", errors.New("the token's /user response has no login")
	}
	return me.Login, nil
}

func createRepo(ctx context.Context, c *client, req mcp.CallToolRequest) (string, error) {
	name, err := req.RequireString("name")
	if err != nil {
		return "", err
	}
	body := map[string]any{
		"name":      name,
		"private":   req.GetBool("private", true),
		"auto_init": req.GetBool("auto_init", false),
	}
	if d := req.GetString("description", ""); d != "" {
		body["description"] = d
	}
	if b := req.GetString("default_branch", ""); b != "" && body["auto_init"] == true {
		body["default_branch"] = b
	}
	route := "/user/repos"
	if owner := strings.TrimSpace(req.GetString("owner", "")); owner != "" {
		me, err := c.login(ctx)
		if err != nil {
			return "", err
		}
		if !strings.EqualFold(owner, me) {
			if owner, err = escape("owner", owner); err != nil {
				return "", err
			}
			route = "/orgs/" + owner + "/repos"
		}
	}
	return c.do(ctx, "POST", route, body)
}

func git(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil {
		return "", fmt.Errorf("git failed: %w\n%s", err, s)
	}
	return s, nil
}

func pushRepo(ctx context.Context, c *client, req mcp.CallToolRequest) (string, error) {
	path, err := req.RequireString("path")
	if err != nil {
		return "", err
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, rest)
	}
	// A shared server has no meaningful working directory.
	if !filepath.IsAbs(path) {
		return "", errors.New("path must be absolute")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	me, err := c.login(ctx)
	if err != nil {
		return "", err
	}
	owner := strings.TrimSpace(req.GetString("owner", me))
	repo := strings.TrimSpace(req.GetString("repo", filepath.Base(path)))
	o, err := escape("owner", owner)
	if err != nil {
		return "", err
	}
	r, err := escape("repo", repo)
	if err != nil {
		return "", err
	}
	base, err := url.Parse(c.base)
	if err != nil || base.Scheme != "https" {
		return "", errors.New("push_repo needs an https FORGEJO_URL")
	}
	remoteURL := c.base + "/" + o + "/" + r + ".git"
	remote := req.GetString("remote", "origin")
	branch := req.GetString("branch", "")
	if branch == "" {
		if branch, err = git(ctx, path, nil, "rev-parse", "--abbrev-ref", "HEAD"); err != nil {
			return "", err
		}
	}
	if branch == "HEAD" {
		return "", errors.New("no checked-out branch; pass branch")
	}
	if strings.HasPrefix(remote, "-") || strings.HasPrefix(branch, "-") {
		return "", errors.New("remote and branch must not start with '-'")
	}
	if req.GetBool("set_remote", true) {
		verb := "add"
		if _, err := git(ctx, path, nil, "remote", "get-url", "--", remote); err == nil {
			verb = "set-url"
		}
		if _, err := git(ctx, path, nil, "remote", verb, "--", remote, remoteURL); err != nil {
			return "", err
		}
	}

	helper, err := os.CreateTemp("", "forgejo-askpass-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(helper.Name())
	_, werr := helper.WriteString(askpass)
	if err := errors.Join(werr, helper.Chmod(0o700), helper.Close()); err != nil {
		return "", err
	}
	// Global config is ignored so an insteadOf rule cannot turn the URL back into
	// SSH. Hooks and credential helpers are off so neither sees the token.
	out, err := git(ctx, path, []string{
		"GIT_ASKPASS=" + helper.Name(), "GIT_ASKPASS_REQUIRE=force", "GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"FORGEJO_GIT_HOST=" + base.Host, "FORGEJO_GIT_USER=" + me, "FORGEJO_GIT_TOKEN=" + c.token,
	}, "-c", "core.hooksPath=/dev/null", "-c", "credential.helper=", "push", "-u", "--", remote, branch)
	if err != nil {
		return "", err
	}
	res, err := json.MarshalIndent(map[string]any{"ok": true, "remote": remote, "url": remoteURL, "branch": branch, "output": out}, "", "  ")
	return string(res), err
}

func addRepoTools(s *server.MCPServer, c *client) {
	add := func(name, desc string, h func(context.Context, *client, mcp.CallToolRequest) (string, error), opts ...mcp.ToolOption) {
		opts = append([]mcp.ToolOption{mcp.WithDescription(desc)}, opts...)
		s.AddTool(mcp.NewTool(name, opts...), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			out, err := h(ctx, c, req)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return mcp.NewToolResultText(out), nil
		})
	}
	str := func(n, d string) mcp.ToolOption { return mcp.WithString(n, mcp.Description(d)) }
	flag := func(n, d string) mcp.ToolOption { return mcp.WithBoolean(n, mcp.Description(d)) }

	add("create_repo", "Create a repository for the token's user or an organization", createRepo,
		mcp.WithString("name", mcp.Required(), mcp.Description("Repository name")),
		str("owner", "User or org (default the token's user)"), str("description", "Description"),
		flag("private", "Private (default true)"), flag("auto_init", "Add an initial README commit"),
		str("default_branch", "Default branch (only with auto_init)"))
	add("push_repo", "Push a local repository over HTTPS with the configured token and point the remote at that URL. Git hooks do not run.", pushRepo,
		mcp.WithString("path", mcp.Required(), mcp.Description("Absolute path of the local repository")),
		str("owner", "User or org (default the token's user)"), str("repo", "Repository name (default the folder name)"),
		str("branch", "Branch (default the checked-out one)"), str("remote", "Remote name (default origin)"),
		flag("set_remote", "Point the remote at the HTTPS URL first (default true)"))
}
