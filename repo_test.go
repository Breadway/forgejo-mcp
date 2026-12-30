package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAskpass(t *testing.T) {
	helper := filepath.Join(t.TempDir(), "askpass")
	if err := os.WriteFile(helper, []byte(askpass), 0o700); err != nil {
		t.Fatal(err)
	}
	for prompt, want := range map[string]string{
		"Username for 'https://git.example': ":              "me\n",
		"Password for 'https://me@git.example': ":           "secret\n",
		"Password for 'https://evil.example': ":             "",
		"Password for 'https://git.example.evil': ":         "",
		"Password for 'https://git.example@evil.example': ": "",
	} {
		cmd := exec.Command(helper, prompt)
		cmd.Env = []string{"FORGEJO_GIT_HOST=git.example", "FORGEJO_GIT_USER=me", "FORGEJO_GIT_TOKEN=secret"}
		out, _ := cmd.Output()
		if string(out) != want {
			t.Errorf("%s: got %q want %q", prompt, out, want)
		}
	}
}
