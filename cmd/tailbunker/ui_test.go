package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"tailscale.com/util/dnsname"
)

var node = "nodekey:" + strings.Repeat("1", 64)
var rotation = "tlpub:" + strings.Repeat("2", 64)

func testModel(t *testing.T) *model {
	t.Helper()
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "container")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	return newModel(config{Container: wrapper, Audit: filepath.Join(dir, "audit")})
}
func press(m *model, code rune) tea.Cmd {
	k := tea.KeyPressMsg{Code: code}
	if code >= ' ' && code < 127 {
		k.Text = string(code)
	}
	_, cmd := m.Update(k)
	return cmd
}

func TestApproval(t *testing.T) {
	m := testModel(t)
	if m.Init() != nil {
		t.Fatal("activation on startup")
	}
	m.Update(statusView("pending", []byte(`{"SchemaVersion":"1","Enabled":true,"FilteredPeers":[{"DNSName":"test","NodeKey":"`+node+`"}]}`)))
	press(m, tea.KeyEnter)
	m.input.SetValue(rotation)
	press(m, tea.KeyEnter)
	if m.page != "review" || !strings.Contains(m.review(), node) || !strings.Contains(m.review(), rotation) {
		t.Fatal(m.review())
	}
	m.Update(tea.PasteMsg{Content: "SIGN"})
	if press(m, tea.KeyEnter) != nil {
		t.Fatal("accepted pasted confirmation")
	}
	for _, r := range "SIGN" {
		press(m, r)
	}
	m.Update(tea.WindowSizeMsg{Width: 45, Height: 14})
	if press(m, tea.KeyEnter) != nil {
		t.Fatal("approved clipped keys")
	}
	if _, err := os.Stat(m.cfg.Audit); !os.IsNotExist(err) {
		t.Fatal("ran early")
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cmd := press(m, tea.KeyEnter)
	if cmd == nil {
		t.Fatal("missing operation")
	}
	m.Update(cmd())
	if m.body != "sign\n"+node+"\n"+rotation {
		t.Fatal(m.body)
	}
	log, err := os.ReadFile(m.cfg.Audit)
	if err != nil || strings.Contains(string(log), node) || !strings.Contains(string(log), "completed") {
		t.Fatal(err, string(log))
	}
}

func TestCancel(t *testing.T) {
	m := testModel(t)
	m.begin(action{"sign", "Sign", "", "SIGN", keys}, node, rotation)
	press(m, tea.KeyEscape)
	if m.page != "menu" || len(m.values) > 0 {
		t.Fatal("approval retained")
	}
	if checkKeys("nodekey:"+strings.Repeat("0", 64), rotation) == nil {
		t.Fatal("accepted zero key")
	}
}

func TestSignerInventory(t *testing.T) {
	raw := []byte(`{"SchemaVersion":"1","PublicKey":"local","TrustedKeys":[
		{"Public":"local","Votes":1,"Meta":{"purpose":"pre-auth key"}},
		{"Public":"retired","Votes":0},
		{"Public":"active","Votes":1}]}`)
	signers := statusView("trusted", raw)
	if strings.TrimSpace(signers.text) != "active\nVotes  1" {
		t.Fatal(signers)
	}
	if status := statusView("status", raw); !strings.Contains(status.text, "Signer trusted   false") {
		t.Fatal(status)
	}
}

func TestRegistrationSuggestions(t *testing.T) {
	for _, id := range []string{"enroll", "recover"} {
		t.Run(id, func(t *testing.T) {
			m := testModel(t)
			for i, item := range m.items() {
				if item.id == id {
					m.cursor = i
					break
				}
			}
			press(m, tea.KeyEnter)
			if id == "recover" {
				for _, value := range []string{"archive.age", "recipient", "tailnet-lock-state-new"} {
					m.input.SetValue(value)
					press(m, tea.KeyEnter)
				}
			}
			first := m.input.Value()
			if !regexp.MustCompile("^[a-z]+-[a-z]+-[0-9]{3}$").MatchString(first) {
				t.Fatal(first)
			}
			press(m, tea.KeyDown)
			if m.input.Value() == first {
				t.Fatal("repeated name")
			}
			m.input.SetValue("custom-name")
			press(m, tea.KeyUp)
			if m.input.Value() != first {
				t.Fatal("lost first suggestion")
			}
			press(m, tea.KeyDown)
			if m.input.Value() != "custom-name" {
				t.Fatal("lost edit")
			}
			m.input.SetValue("-invalid")
			press(m, tea.KeyEnter)
			if m.page != "input" || m.notice == "" {
				t.Fatal("accepted invalid hostname")
			}
			press(m, tea.KeyDown)
			chosen := m.input.Value()
			press(m, tea.KeyEnter)
			if m.page != "review" || !strings.Contains(m.review(), chosen) {
				t.Fatal(m.review())
			}
		})
	}
}

func TestConfiguredName(t *testing.T) {
	m := newModel(config{Mode: "Local", SignerHostname: "preferred"})
	m.begin(local[len(local)-1])
	if m.input.Value() != "preferred" {
		t.Fatal(m.input.Value())
	}
	press(m, tea.KeyDown)
	press(m, tea.KeyUp)
	if m.input.Value() != "preferred" {
		t.Fatal(m.input.Value())
	}
}

func TestRegistrationNameVocabulary(t *testing.T) {
	for _, adj := range adjectives {
		for _, noun := range nouns {
			name := adj + "-" + noun + "-999"
			if err := dnsname.ValidLabel(name); err != nil {
				t.Errorf("%q: %v", name, err)
			}
		}
	}
}
