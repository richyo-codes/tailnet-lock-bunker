package main

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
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

// Decode the terminal glyphs independently of the QR encoder.
func TestTerminalQRRoundTrip(t *testing.T) {
	decoder, err := exec.LookPath("zbarimg")
	if err != nil {
		t.Skip("install zbar-tools to decode terminal QR codes")
	}
	for _, payload := range []string{transferTag + " " + node + " " + rotation, "short QR payload"} {
		rows := strings.Split(ansi.Strip(renderQR(payload, 200, 100)), "\n")
		const scale = 6
		img := image.NewGray(image.Rect(0, 0, len([]rune(rows[0]))*scale, 2*len(rows)*scale))
		draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
		for y, row := range rows {
			for x, r := range []rune(row) {
				for half, glyph := range []rune{'▀', '▄'} {
					if r == '█' || r == glyph {
						pos := image.Pt(x*scale, (2*y+half)*scale)
						draw.Draw(img, image.Rect(0, 0, scale, scale).Add(pos), image.Black, image.Point{}, draw.Src)
					}
				}
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), decoder, "--quiet", "--raw", "-")
		cmd.Stdin = &buf
		data, err := cmd.Output()
		if err != nil || string(data) != payload+"\n" {
			t.Fatalf("decoded %q, want %q, error %v", data, payload, err)
		}
	}
}
