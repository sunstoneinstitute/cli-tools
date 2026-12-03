// opkssh-login runs `opkssh login` and opens its sign-in page in oidc-browser,
// which closes the window when login completes.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

const (
	openPrefix   = "Open your browser to: "
	loginPath    = "/login"
	callbackPath = "/login-callback"
	// Key file under ~/.ssh. opkssh's default (id_ecdsa) is often taken by a personal key.
	keyFile = "id_opkssh_ecdsa"
)

// loginArgs returns the `opkssh login` argv. It adds `-i ~/.ssh/id_opkssh_ecdsa`
// unless args already set the key file.
func loginArgs(args []string, home string) []string {
	out := []string{"login", "--disable-browser-open"}
	for _, a := range args {
		if a == "-i" || a == "--private-key-file" ||
			strings.HasPrefix(a, "-i=") || strings.HasPrefix(a, "--private-key-file=") {
			return append(out, args...)
		}
	}
	out = append(out, "-i", filepath.Join(home, ".ssh", keyFile))
	return append(out, args...)
}

// loginURL returns the local sign-in URL from an opkssh "Open your browser" line.
func loginURL(line string) (*url.URL, bool) {
	rest, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), openPrefix)
	if !ok {
		return nil, false
	}
	u, err := url.Parse(strings.TrimSpace(rest))
	if err != nil || u.Scheme != "http" || u.Path != loginPath {
		return nil, false
	}
	if h := u.Hostname(); h != "localhost" && h != "127.0.0.1" {
		return nil, false
	}
	if u.Port() == "" {
		return nil, false
	}
	return u, true
}

// openerCommand returns the argv that opens u, or nil when no opener exists.
func openerCommand(u *url.URL, lookPath func(string) (string, error), goos string) []string {
	if p, err := lookPath("oidc-browser"); err == nil {
		return []string{p, "--port", u.Port(), "--callback-path", callbackPath, u.String()}
	}
	if goos == "darwin" {
		return []string{"open", u.String()}
	}
	return nil
}

// relay copies r to w unchanged, calling open for each sign-in line.
func relay(r io.Reader, w io.Writer, open func(*url.URL)) error {
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadString('\n')
		if line != "" {
			if _, werr := io.WriteString(w, line); werr != nil {
				return werr
			}
			if u, ok := loginURL(line); ok {
				open(u)
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func startOpener(u *url.URL) {
	argv := openerCommand(u, exec.LookPath, runtime.GOOS)
	if argv == nil {
		return
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "opkssh-login: start %s: %v\n", argv[0], err)
		return
	}
	go func() { _ = cmd.Wait() }()
}

func main() {
	path, err := exec.LookPath("opkssh")
	if err != nil {
		fmt.Fprintln(os.Stderr, "opkssh-login: opkssh not found on PATH (brew install opkssh)")
		os.Exit(127)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "opkssh-login: %v\n", err)
		os.Exit(1)
	}
	cmd := exec.Command(path, loginArgs(os.Args[1:], home)...)
	cmd.Stdin = os.Stdin
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		fmt.Fprintf(os.Stderr, "opkssh-login: %v\n", err)
		os.Exit(1)
	}
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "opkssh-login: %v\n", err)
		os.Exit(1)
	}
	go func() {
		for s := range sigs {
			_ = cmd.Process.Signal(s)
		}
	}()
	if err := relay(stdout, os.Stdout, startOpener); err != nil {
		fmt.Fprintf(os.Stderr, "opkssh-login: %v\n", err)
	}
	err = cmd.Wait()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		os.Exit(ee.ExitCode())
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "opkssh-login: %v\n", err)
		os.Exit(1)
	}
}
