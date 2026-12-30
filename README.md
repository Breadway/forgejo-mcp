# forgejo-mcp

A minimal MCP server for Forgejo (and Gitea-compatible) instances, written in Go.
It speaks stdio by default, or Streamable HTTP with `-http 127.0.0.1:PORT` so that
one process can serve every client.

## Config

Environment variables (both optional):

- `FORGEJO_URL` — base URL of the instance. Defaults to `https://git.breadway.dev`.
- `FORGEJO_TOKEN` — API token. Defaults to reading `~/.config/forgejo/token`.

## Build

```
go build -o forgejo-mcp .
```

## Tools

`list_repos`, `search_repos`, `get_repo`, `list_issues`, `get_issue`,
`create_issue`, `edit_issue`, `comment_issue`, `list_pulls`, `get_pull`,
`create_pull`, `edit_pull`, `merge_pull`, `create_repo`, `push_repo`, `list_pull_files`, `list_branches`,
`get_file_contents`, `list_commits`, `get_commit_status`, `list_labels`,
`list_milestones`, `whoami`, `list_my_orgs`.

List endpoints (`list_repos`, `search_repos`, `list_issues`, `list_pulls`,
`list_pull_files`, `list_branches`, `list_commits`, `list_labels`,
`list_milestones`) take optional `page`/`limit` args.

`edit_issue`/`edit_pull` only change metadata. `merge_pull` merges. `push_repo` takes an
absolute path and runs without git hooks. Not implemented: repository delete, file
write or delete, release and tag management.

## Claude Code

```
claude mcp add forgejo /usr/local/bin/forgejo-mcp
```
