package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tailscale.com/tailcfg"
	"tailscale.com/tka"
	"tailscale.com/tstest/tkatest"
	"tailscale.com/types/key"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTransfer(t *testing.T) {
	k := key.NewTLPrivate()
	pin := k.Public().CLIString()
	node := key.NewNode().Public()
	rotation := key.NewTLPrivate()
	q, err := parse(node.String(), rotation.Public().CLIString())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "transfer")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(q.text())
	q, _, err = read(file, 3)
	if err != nil {
		t.Fatal(err)
	}
	line, err := q.sign(k)
	if err != nil {
		t.Fatal(err)
	}
	write(line)
	q, extra, err := read(file, 5)
	if err != nil {
		t.Fatal(err)
	}
	_, s, err := q.verify(extra, pin)
	if err != nil {
		t.Fatal(err)
	}
	state := tka.CreateStateForTest(tka.Key{Kind: tka.Key25519, Public: k.Public().Verifier(), Votes: 1})
	authority, _, err := tka.Create(tka.ChonkMem(), state, k)
	if err != nil {
		t.Fatal(err)
	}
	relay := key.NewNode().Public()
	rt := transport(func(r *http.Request) (*http.Response, error) {
		copyBody, err := r.GetBody()
		if err != nil {
			t.Fatal(err)
		}
		defer copyBody.Close()
		var body tailcfg.TKASubmitSignatureRequest
		if err := json.NewDecoder(copyBody).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if r.Method != "GET" || r.URL.Path != "/machine/tka/sign" || body.NodeKey != relay {
			t.Fatal("invalid relay request")
		}
		if err := authority.NodeKeyAuthorized(node, body.Signature); err != nil {
			t.Fatal(err)
		}
		next := key.NewNode().Public()
		rotated, err := tka.ResignNKS(rotation, next, body.Signature)
		if err != nil {
			t.Fatal(err)
		}
		if err := authority.NodeKeyAuthorized(next, rotated); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		_, target, err := tkatest.HandleTKASign(rec, r, authority)
		if err != nil || *target != node {
			t.Fatalf("Tailscale test control rejected request: %v", err)
		}
		return rec.Result(), nil
	})
	if err := submit(context.Background(), rt, relay, s); err != nil {
		t.Fatal(err)
	}
	if _, _, err := q.verify(extra, rotation.Public().CLIString()); err == nil {
		t.Fatal("wrong pin")
	}
	changed := q
	changed.rotation = k.Public()
	if _, _, err := changed.verify(extra, pin); err == nil {
		t.Fatal("modified rotation")
	}
	changed = q
	changed.node = relay
	if _, _, err := changed.verify(extra, pin); err == nil {
		t.Fatal("modified node")
	}
	for _, bad := range []string{"", line + " extra", strings.Repeat("a", 2048), strings.Replace(line, "nodekey:", "bad:", 1)} {
		write(bad)
		if _, _, err := read(file, 5); err == nil {
			t.Fatal("accepted invalid input")
		}
	}
}

func TestSubmitFailure(t *testing.T) {
	relay := key.NewNode().Public()
	for _, tc := range []struct {
		name string
		code int
		body string
	}{
		{"rejected", http.StatusForbidden, "{}"},
		{"unavailable", http.StatusServiceUnavailable, "{}"},
		{"empty response", http.StatusOK, ""},
		{"truncated response", http.StatusOK, "{"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := transport(func(*http.Request) (*http.Response, error) {
				rec := httptest.NewRecorder()
				rec.WriteHeader(tc.code)
				rec.WriteString(tc.body)
				return rec.Result(), nil
			})
			if err := submit(context.Background(), rt, relay, tka.NodeKeySignature{}); err == nil {
				t.Fatal("reported successful submission")
			}
		})
	}
}

func TestTPM(t *testing.T) {
	if os.Getenv("BUNKER_TEST_TPM") != "1" {
		t.Skip("opt in to a disposable TPM test")
	}
	d := t.TempDir()
	k, err := openKey(d, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := openKey(d, true); err == nil {
		t.Fatal("overwrote existing key")
	}
	got, err := openKey(d, false)
	if err != nil || !k.Equal(got) {
		t.Fatalf("failed to reopen: %v", err)
	}
}
