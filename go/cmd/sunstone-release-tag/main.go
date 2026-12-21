// sunstone-release-tag signs and pushes the release tag vX.Y.Z for the
// repository in the current directory. It checks the checkout, the version
// source and the signing key first, and needs a terminal because release keys
// ask for a PIN and a touch.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	org         = "sunstoneinstitute"
	signersVar  = "SUNSTONE_ALLOWED_TAG_SIGNERS"
	keyConfig   = "sunstone.releaseSigningKey"
	exitNotATTY = 3
)

var (
	tagRE          = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)
	tomlVersionRE  = regexp.MustCompile(`^version\s*=\s*"([^"]+)"`)
	tomlDynamicRE  = regexp.MustCompile(`^dynamic\s*=.*"version"`)
	githubRemoteRE = regexp.MustCompile(`github\.com[:/]([^/]+)/([^/]+?)(\.git)?/?$`)
)

// tomlVersion returns the `version = "..."` value in the first of the given
// TOML sections that has one. dynamic is true when such a section instead
// lists "version" under `dynamic` (hatch-vcs and friends).
func tomlVersion(text string, sections ...string) (version string, dynamic bool) {
	for _, want := range sections {
		section := ""
		for _, raw := range strings.Split(text, "\n") {
			line := strings.TrimSpace(raw)
			if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
				section = line
				continue
			}
			if section != want {
				continue
			}
			if m := tomlVersionRE.FindStringSubmatch(line); m != nil {
				return m[1], false
			}
			if tomlDynamicRE.MatchString(line) {
				dynamic = true
			}
		}
	}
	return "", dynamic
}

// versionIn returns the version a file declares. skip is true when the file
// leaves the version to the tag (a dynamic pyproject version).
func versionIn(path string) (version string, skip bool, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	name := filepath.Base(path)
	switch name {
	case "Cargo.toml":
		if v, _ := tomlVersion(string(b), "[workspace.package]", "[package]"); v != "" {
			return v, false, nil
		}
		return "", false, errors.New("Cargo.toml has no version under [workspace.package] or [package]")
	case "pyproject.toml":
		v, dynamic := tomlVersion(string(b), "[project]")
		if v == "" && !dynamic {
			return "", false, errors.New("pyproject.toml has no version under [project]")
		}
		return v, v == "", nil
	case "VERSION":
		return strings.TrimSpace(string(b)), false, nil
	}
	return "", false, fmt.Errorf("unsupported version file %s (want VERSION, Cargo.toml or pyproject.toml)", name)
}

// versionSource returns the version the repository at root declares and the
// file it came from. override is a path relative to root, "none", or empty for
// the first of VERSION, Cargo.toml and pyproject.toml in root. file is empty
// when the tag is the only version source, and the caller skips the check.
func versionSource(root, override string) (version, file string, err error) {
	candidates := []string{"VERSION", "Cargo.toml", "pyproject.toml"}
	switch override {
	case "none":
		return "", "", nil
	case "":
	default:
		candidates = []string{override}
	}
	for _, rel := range candidates {
		path := filepath.Join(root, rel)
		if _, statErr := os.Stat(path); statErr != nil {
			if override != "" {
				return "", "", fmt.Errorf("--version-file %s: %w", rel, statErr)
			}
			continue
		}
		v, skip, err := versionIn(path)
		if err != nil || skip {
			return "", "", err
		}
		return v, rel, nil
	}
	return "", "", nil
}

// keyIdentity returns the "<type> <base64>" part of a public key file's content.
func keyIdentity(pub string) (string, error) {
	f := strings.Fields(pub)
	if len(f) < 2 {
		return "", errors.New("not an OpenSSH public key")
	}
	return f[0] + " " + f[1], nil
}

// signerListed reports whether the key identity is on a non-comment line of an
// allowed_signers list.
func signerListed(signers, identity string) bool {
	for _, line := range strings.Split(signers, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.Contains(line+" ", " "+identity+" ") {
			return true
		}
	}
	return false
}

// repoSlug returns owner/name from a GitHub remote URL.
func repoSlug(remoteURL string) (string, bool) {
	m := githubRemoteRE.FindStringSubmatch(strings.TrimSpace(remoteURL))
	if m == nil {
		return "", false
	}
	return m[1] + "/" + m[2], true
}

// defaultBranch parses `git ls-remote --symref origin HEAD` output.
func defaultBranch(lsRemote string) (string, bool) {
	for _, line := range strings.Split(lsRemote, "\n") {
		if rest, ok := strings.CutPrefix(line, "ref: refs/heads/"); ok {
			if name, _, ok := strings.Cut(rest, "\t"); ok {
				return name, true
			}
		}
	}
	return "", false
}

// shellQuote single-quotes s for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// rerunCommand returns the pasteable command that repeats this invocation in dir.
func rerunCommand(dir string, args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = shellQuote(a)
	}
	return "cd " + shellQuote(dir) + " && sunstone-release-tag " + strings.Join(quoted, " ")
}

func output(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// interactive runs a command attached to the terminal, for PIN and touch prompts.
func interactive(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// stdinIsTTY asks test(1), because a character-device check also accepts /dev/null.
func stdinIsTTY() bool {
	cmd := exec.Command("test", "-t", "0")
	cmd.Stdin = os.Stdin
	return cmd.Run() == nil
}

// allowedSigners fetches the org signer list. Org admins read the org variable.
// Everyone else reads it through a repository it is shared with.
func allowedSigners(slug string) (string, error) {
	if v, err := exec.Command("gh", "api", "orgs/"+org+"/actions/variables/"+signersVar, "--jq", ".value").Output(); err == nil && strings.TrimSpace(string(v)) != "" {
		return string(v), nil
	}
	v, err := output("gh", "api", "repos/"+slug+"/actions/organization-variables", "--paginate",
		"--jq", `.variables[] | select(.name == "`+signersVar+`") | .value`)
	if err != nil || v == "" {
		return "", fmt.Errorf("could not read the org variable %s through gh (is it shared with %s?)", signersVar, slug)
	}
	return v, nil
}

func run(tag, versionFile string) error {
	root, err := output("git", "rev-parse", "--show-toplevel")
	if err != nil {
		return errors.New("not inside a git repository")
	}
	if err := os.Chdir(root); err != nil {
		return err
	}
	remoteURL, err := output("git", "remote", "get-url", "origin")
	if err != nil {
		return errors.New("no origin remote")
	}
	slug, ok := repoSlug(remoteURL)
	if !ok || !strings.HasPrefix(slug, org+"/") {
		return fmt.Errorf("origin (%s) is not a github.com/%s repository", remoteURL, org)
	}

	symref, err := output("git", "ls-remote", "--symref", "origin", "HEAD")
	if err != nil {
		return errors.New("could not reach origin")
	}
	branch, ok := defaultBranch(symref)
	if !ok {
		return errors.New("could not determine the default branch of origin")
	}
	if current, _ := output("git", "symbolic-ref", "--short", "-q", "HEAD"); current != branch {
		return fmt.Errorf("on %q, switch to the default branch %q first", current, branch)
	}
	upstream := "refs/remotes/origin/" + branch
	if _, err := output("git", "fetch", "--quiet", "origin", "+refs/heads/"+branch+":"+upstream); err != nil {
		return errors.New("git fetch failed")
	}
	head, _ := output("git", "rev-parse", "HEAD")
	if remote, _ := output("git", "rev-parse", upstream); head != remote {
		return fmt.Errorf("%s is not up to date with origin/%s, pull or push first", branch, branch)
	}
	if dirty, _ := output("git", "status", "--porcelain"); dirty != "" {
		return errors.New("working tree is not clean, commit or stash first")
	}
	tagRef := "refs/tags/" + tag
	if exec.Command("git", "rev-parse", "--verify", "--quiet", tagRef).Run() == nil {
		return fmt.Errorf("tag %s already exists locally", tag)
	}
	if existing, _ := output("git", "ls-remote", "origin", tagRef); existing != "" {
		return fmt.Errorf("tag %s already exists on origin", tag)
	}

	version, file, err := versionSource(root, versionFile)
	if err != nil {
		return err
	}
	switch {
	case file == "":
		fmt.Println("No version file, the tag is the version.")
	case "v"+version != tag:
		return fmt.Errorf("%s says %s, not %s. Merge the release PR first", file, version, strings.TrimPrefix(tag, "v"))
	default:
		fmt.Printf("%s matches %s.\n", file, tag)
	}

	keyPath, err := output("git", "config", "--global", "--type=path", "--get", keyConfig)
	if err != nil || keyPath == "" {
		return fmt.Errorf("no release key set. Run: git config --global %s ~/.ssh/<release key>.pub", keyConfig)
	}
	pub, err := os.ReadFile(keyPath)
	if err != nil {
		return fmt.Errorf("%s (%s): %w", keyConfig, keyPath, err)
	}
	identity, err := keyIdentity(string(pub))
	if err != nil {
		return fmt.Errorf("%s: %w", keyPath, err)
	}
	signers, err := allowedSigners(slug)
	if err != nil {
		return err
	}
	if !signerListed(signers, identity) {
		return fmt.Errorf("%s is not in the org variable %s, so CI would reject the tag", keyPath, signersVar)
	}

	fmt.Printf("Signing %s at %s with %s. Enter the PIN and touch the key when asked.\n", tag, head[:12], keyPath)
	if err := interactive("git", "-c", "gpg.format=ssh", "-c", "gpg.ssh.program=ssh-keygen",
		"-c", "user.signingkey="+keyPath, "tag", "-s", tag, "-m", "Release "+tag); err != nil {
		return errors.New("signing failed, no tag was created")
	}

	tmp, err := os.CreateTemp("", "allowed_signers")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(signers); err != nil {
		return err
	}
	tmp.Close()
	if err := interactive("git", "-c", "gpg.format=ssh", "-c", "gpg.ssh.program=ssh-keygen",
		"-c", "gpg.ssh.allowedSignersFile="+tmp.Name(), "-c", "gpg.minTrustLevel=fully",
		"tag", "-v", tag); err != nil {
		_ = exec.Command("git", "tag", "-d", tag).Run()
		return fmt.Errorf("the new tag does not verify against %s, deleted local tag %s", signersVar, tag)
	}

	if err := interactive("git", "push", "origin", tagRef); err != nil {
		return fmt.Errorf("push failed. Retry: git push origin %s   Or abandon: git tag -d %s", tagRef, tag)
	}
	fmt.Printf("Pushed %s. The release workflow in %s is now running.\n", tag, slug)
	return nil
}

func main() {
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "usage: sunstone-release-tag [--version-file PATH|none] vX.Y.Z\n\n"+
			"Signs the annotated tag vX.Y.Z on the default branch with your release key\n"+
			"(git config --global %s) and pushes it. Run it from a terminal.\n\n", keyConfig)
		flag.PrintDefaults()
	}
	versionFile := flag.String("version-file", "", "version file relative to the repo root, or \"none\" when the tag is the version\n"+
		"(default: the first of VERSION, Cargo.toml, pyproject.toml in the repo root)")
	flag.Parse()
	if flag.NArg() != 1 || !tagRE.MatchString(flag.Arg(0)) {
		flag.Usage()
		os.Exit(2)
	}
	tag := flag.Arg(0)
	if !stdinIsTTY() {
		dir, _ := os.Getwd()
		fmt.Fprintf(os.Stderr, "sunstone-release-tag needs a terminal for the release key's PIN and touch.\n"+
			"Run this in your own terminal:\n\n  %s\n", rerunCommand(dir, os.Args[1:]))
		os.Exit(exitNotATTY)
	}
	if err := run(tag, *versionFile); err != nil {
		fmt.Fprintln(os.Stderr, "sunstone-release-tag:", err)
		os.Exit(1)
	}
}
