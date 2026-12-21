package main

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestVersionSource(t *testing.T) {
	tests := []struct {
		name, file, content string
		version, source     string
		wantErr             bool
	}{
		{"VERSION file", "VERSION", "0.3.1\n", "0.3.1", "VERSION", false},
		{"cargo workspace", "Cargo.toml", "[workspace]\nmembers = [\"a\"]\n\n[workspace.package]\nversion = \"0.6.0\"\nedition = \"2021\"\n\n[workspace.dependencies]\nfoo = { version = \"1\" }\n", "0.6.0", "Cargo.toml", false},
		{"cargo package", "Cargo.toml", "[package]\nname = \"x\"\nversion = \"1.2.3\"\n", "1.2.3", "Cargo.toml", false},
		{"cargo without version", "Cargo.toml", "[workspace]\nmembers = []\n", "", "", true},
		{"pyproject static", "pyproject.toml", "[build-system]\nrequires = [\"hatchling\"]\n\n[project]\nname = \"x\"\nversion = \"1.25.0\"\n\n[tool.ruff]\ntarget-version = \"py312\"\n", "1.25.0", "pyproject.toml", false},
		{"pyproject dynamic", "pyproject.toml", "[project]\nname = \"x\"\ndynamic = [\"version\"]\n", "", "", false},
		{"pyproject without version", "pyproject.toml", "[project]\nname = \"x\"\n", "", "", true},
		{"tag only", "README.md", "hello\n", "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, tt.file, tt.content)
			version, source, err := versionSource(dir, "")
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if version != tt.version || source != tt.source {
				t.Errorf("got (%q, %q), want (%q, %q)", version, source, tt.version, tt.source)
			}
		})
	}
}

func TestVersionSourcePrefersVersionFile(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "VERSION", "2.0.0\n")
	write(t, dir, "pyproject.toml", "[project]\nversion = \"1.0.0\"\n")
	if v, f, _ := versionSource(dir, ""); v != "2.0.0" || f != "VERSION" {
		t.Errorf("got (%q, %q)", v, f)
	}
}

func TestVersionSourceOverride(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "Cargo.toml", "[workspace.package]\nversion = \"0.1.0\"\n")
	if err := os.MkdirAll(filepath.Join(dir, "clients", "python"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "clients/python/pyproject.toml", "[project]\nversion = \"1.4.0\"\n")
	if v, f, err := versionSource(dir, "none"); v != "" || f != "" || err != nil {
		t.Errorf("none: got (%q, %q, %v)", v, f, err)
	}
	if v, f, err := versionSource(dir, "clients/python/pyproject.toml"); v != "1.4.0" || f != "clients/python/pyproject.toml" || err != nil {
		t.Errorf("path: got (%q, %q, %v)", v, f, err)
	}
	if _, _, err := versionSource(dir, "missing/VERSION"); err == nil {
		t.Error("want error for a missing override file")
	}
	if _, _, err := versionSource(dir, "go.mod"); err == nil {
		t.Error("want error for an unsupported override file")
	}
}

const (
	keyA = "sk-ssh-ed25519@openssh.com AAAAGnNrLXNzaC1lZDI1NTE5QG9wZW5zc2guY29tAAAAIA3iOw69"
	keyB = "sk-ssh-ed25519@openssh.com AAAAGnNrLXNzaC1lZDI1NTE5QG9wZW5zc2guY29tAAAAID7z"
)

func TestSignerListed(t *testing.T) {
	signers := "# release keys\n" +
		"stig@sunstoneinstitute.ai namespaces=\"git\" " + keyA + "\n" +
		"# stig@sunstoneinstitute.ai namespaces=\"git\" " + keyB + "\n"
	if !signerListed(signers, keyA) {
		t.Error("listed key not found")
	}
	if signerListed(signers, keyB) {
		t.Error("commented-out key counted as listed")
	}
	if signerListed(signers, keyA[:len(keyA)-4]) {
		t.Error("key prefix counted as listed")
	}
	if !signerListed("a@b "+keyA+" yubi1\n", keyA) {
		t.Error("key followed by a comment not found")
	}
}

func TestKeyIdentity(t *testing.T) {
	got, err := keyIdentity(keyA + " stig@laptop\n")
	if err != nil || got != keyA {
		t.Errorf("got (%q, %v)", got, err)
	}
	if _, err := keyIdentity("garbage"); err == nil {
		t.Error("want error for a non-key")
	}
}

func TestRepoSlug(t *testing.T) {
	tests := []struct {
		url, want string
		ok        bool
	}{
		{"git@github.com:sunstoneinstitute/horndb.git", "sunstoneinstitute/horndb", true},
		{"https://github.com/sunstoneinstitute/sunstone-py", "sunstoneinstitute/sunstone-py", true},
		{"https://github.com/sunstoneinstitute/cli-tools.git\n", "sunstoneinstitute/cli-tools", true},
		{"ssh://git@github.com/sunstoneinstitute/edge-agent.git", "sunstoneinstitute/edge-agent", true},
		{"https://gitlab.com/a/b.git", "", false},
	}
	for _, tt := range tests {
		got, ok := repoSlug(tt.url)
		if got != tt.want || ok != tt.ok {
			t.Errorf("repoSlug(%q) = (%q, %v), want (%q, %v)", tt.url, got, ok, tt.want, tt.ok)
		}
	}
}

func TestDefaultBranch(t *testing.T) {
	got, ok := defaultBranch("ref: refs/heads/main\tHEAD\n3646e63aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\tHEAD\n")
	if !ok || got != "main" {
		t.Errorf("got (%q, %v)", got, ok)
	}
	if _, ok := defaultBranch("3646e63\tHEAD\n"); ok {
		t.Error("want !ok without a symref line")
	}
}

func TestTagRE(t *testing.T) {
	for tag, want := range map[string]bool{"v1.2.3": true, "v0.10.0": true, "1.2.3": false, "v1.2": false, "v1.2.3-rc1": false, "deploy-1.2.3": false} {
		if tagRE.MatchString(tag) != want {
			t.Errorf("tagRE(%q) != %v", tag, want)
		}
	}
}

func TestRerunCommand(t *testing.T) {
	tests := []struct {
		name string
		dir  string
		args []string
		want string
	}{
		{"plain", "/src/repo", []string{"v1.2.3"}, "cd '/src/repo' && sunstone-release-tag 'v1.2.3'"},
		{"injection", "/src/repo", []string{"--version-file", "x; echo PWNED", "v1.2.3"}, "cd '/src/repo' && sunstone-release-tag '--version-file' 'x; echo PWNED' 'v1.2.3'"},
		{"single quote", "/src/repo", []string{"--version-file", "it's", "v1.2.3"}, "cd '/src/repo' && sunstone-release-tag '--version-file' 'it'\\''s' 'v1.2.3'"},
		{"dir with space", "/src/my repo", []string{"v1.2.3"}, "cd '/src/my repo' && sunstone-release-tag 'v1.2.3'"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rerunCommand(tt.dir, tt.args); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
