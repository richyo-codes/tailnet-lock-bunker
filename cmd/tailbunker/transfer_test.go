package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestRequestAndExport(t *testing.T) {
	m := testModel(t)
	m.tab = 2
	cmd := m.begin(relay[0], node, rotation)
	m.Update(cmd())
	want := transferTag + " " + node + " " + rotation
	if m.body != want || !m.exportable {
		t.Fatal(m.body)
	}
	press(m, 'r')
	if !strings.Contains(m.View().Content, "QR needs") {
		t.Fatal("cropped QR")
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 50})
	qr := ansi.Strip(m.View().Content)
	if !strings.ContainsAny(qr, "▀▄") || strings.Count(qr, "\n") < 25 {
		t.Fatal("missing QR")
	}
	press(m, tea.KeyEscape)
	press(m, 's')
	path := filepath.Join(t.TempDir(), "request")
	m.input.SetValue(path)
	press(m, tea.KeyEnter)
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want+"\n" {
		t.Fatal(err, string(data))
	}
	if saveTransfer(path, "changed") == nil {
		t.Fatal("overwrote transfer")
	}
}

func TestOfflineSignUsesReviewedSnapshot(t *testing.T) {
	m := testModel(t)
	m.tab = 1
	path := filepath.Join(t.TempDir(), "request")
	line := transferTag + " " + node + " " + rotation
	if err := os.WriteFile(path, []byte(line), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.cfg.Container, []byte(`#!/bin/sh
set -eu
test "$1 $2" = "bunker sign"
read -r approval
test "$approval" = SIGN
read -r request < "$3"
echo "$request `+rotation+` `+strings.Repeat("a", 128)+`"
`), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := m.begin(offline[0], path)
	m.Update(cmd())
	if m.page != "review" || !strings.Contains(m.review(), rotation) {
		t.Fatal(m.page, m.body)
	}
	if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, r := range "SIGN" {
		press(m, r)
	}
	cmd = press(m, tea.KeyEnter)
	m.Update(cmd())
	if !m.exportable || !strings.HasPrefix(m.body, line+" ") {
		t.Fatal(m.body)
	}
}

func TestRejectTransfer(t *testing.T) {
	m := testModel(t)
	m.tab = 2
	line := transferTag + " " + node + " " + rotation
	for _, bad := range []string{line, line + " wrong pin", line + " " + rotation + " sig\nextra"} {
		cmd := m.begin(relay[2], bad, rotation)
		if _, next := m.Update(cmd()); next != nil || m.page != "output" {
			t.Fatal("accepted invalid transfer")
		}
	}
}

func TestScan(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	line := transferTag + " " + node + " " + rotation
	if err := os.WriteFile(filepath.Join(dir, "zbarcam"), []byte("#!/bin/sh\necho '"+line+"'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	got, err := readTransfer(t.Context(), ":scan")
	if err != nil || got != line+"\n" {
		t.Fatal(got, err)
	}
}
