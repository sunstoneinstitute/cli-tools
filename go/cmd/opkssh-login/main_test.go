package main

import (
	"bytes"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestLoginURL(t *testing.T) {
	tests := []struct {
		name string
		line string
		want string
		ok   bool
	}{
		{"localhost", "Open your browser to: http://localhost:3000/login", "http://localhost:3000/login", true},
		{"127.0.0.1", "Open your browser to: http://127.0.0.1:3000/login", "http://127.0.0.1:3000/login", true},
		{"https", "Open your browser to: https://localhost:3000/login", "", false},
		{"other host", "Open your browser to: http://example.com:3000/login", "", false},
		{"no port", "Open your browser to: http://localhost/login", "", false},
		{"other path", "Open your browser to: http://localhost:3000/other", "", false},
		{"unrelated", "Waiting for login...", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, ok := loginURL(tt.line)
			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v", ok, tt.ok)
			}
			if ok && u.String() != tt.want {
				t.Errorf("url = %s, want %s", u, tt.want)
			}
		})
	}
}

func TestOpenerCommand(t *testing.T) {
	u, _ := url.Parse("http://localhost:3000/login")
	found := func(name string) (string, error) { return "/bin/" + name, nil }
	missing := func(name string) (string, error) { return "", errors.New("not found") }
	onlyOpen := func(name string) (string, error) {
		if name == "oidc-browser" {
			return "", errors.New("not found")
		}
		return "/usr/bin/" + name, nil
	}
	tests := []struct {
		name     string
		lookPath func(string) (string, error)
		goos     string
		want     []string
	}{
		{"oidc-browser", found, "darwin", []string{"/bin/oidc-browser", "--port", "3000", "--callback-path", "/login-callback", "http://localhost:3000/login"}},
		{"darwin fallback", onlyOpen, "darwin", []string{"open", "http://localhost:3000/login"}},
		{"linux none", missing, "linux", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := openerCommand(u, tt.lookPath, tt.goos)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLoginArgs(t *testing.T) {
	base := []string{"login", "--disable-browser-open"}
	key := []string{"-i", "/home/u/.ssh/id_opkssh_ecdsa"}
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"default key file", []string{"--auto-refresh"}, append(append(base[:2:2], key...), "--auto-refresh")},
		{"-i given", []string{"-i", "/k"}, append(base[:2:2], "-i", "/k")},
		{"-i= given", []string{"-i=/k"}, append(base[:2:2], "-i=/k")},
		{"long flag given", []string{"--private-key-file", "/k"}, append(base[:2:2], "--private-key-file", "/k")},
		{"long flag= given", []string{"--private-key-file=/k"}, append(base[:2:2], "--private-key-file=/k")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := loginArgs(tt.args, "/home/u")
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRelay(t *testing.T) {
	in := "starting\nOpen your browser to: http://localhost:3000/login\ndone\n"
	var out bytes.Buffer
	opened := 0
	if err := relay(strings.NewReader(in), &out, func(*url.URL) { opened++ }); err != nil {
		t.Fatal(err)
	}
	if out.String() != in {
		t.Errorf("output %q, want %q", out.String(), in)
	}
	if opened != 1 {
		t.Errorf("open called %d times, want 1", opened)
	}
}
