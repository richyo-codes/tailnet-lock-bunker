package main

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/skip2/go-qrcode"
)

const transferTag = "tailnet-lock-direct-v1"
const source = "Transfer file, pasted line or :scan"

var offline = []action{
	{"offline-sign", "Sign request", "Read a request with the Docker network disabled.", "SIGN", []string{source}},
	{"public", "Public key", "Read the offline TPM signing key's public half.", "", nil},
	{"init", "Create offline key", "Create a TPM-sealed key in tailnet-lock-bunker-keys.", "INIT", nil},
}
var relay = []action{
	{"request", "Create request", "Generate a transfer line and QR code.", "", keys},
	{"verify", "Verify response", "Use the signer pin recorded independently.", "", []string{source, "Trusted signer pin"}},
	{"submit", "Submit response", "Check both keys and the independent signer pin.", "SUBMIT", []string{source, "Trusted signer pin"}},
	{"relay", "Register relay", "Connect the online relay as an ordinary node.", "ENROLL", nil},
}

type loaded struct {
	line string
	err  error
}

func scan(ctx context.Context) (string, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(ctx, "zbarcam", "--quiet", "--nodisplay", "--raw", "-Sdisable", "-Sqrcode.enable")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err = cmd.Start(); err != nil {
		return "", err
	}
	line, readErr := bufio.NewReader(io.LimitReader(out, 1025)).ReadString('\n')
	stop()
	cmd.Wait()
	if readErr != nil {
		return "", errors.New("camera stopped before a complete QR scan")
	}
	return line, nil
}

func readTransfer(ctx context.Context, input string) (string, error) {
	if input == ":scan" {
		return scan(ctx)
	}
	if strings.HasPrefix(input, transferTag+" ") {
		return input, nil
	}
	info, err := os.Lstat(input)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("expected a regular transfer file")
	}
	f, err := os.Open(input)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 1025))
	return string(data), err
}

func transferKeys(line string, response bool) ([]string, error) {
	fields := strings.Split(strings.TrimSuffix(line, "\n"), " ")
	count := 3
	if response {
		count = 5
	}
	if len(line) > 1024 || len(fields) != count || fields[0] != transferTag || strings.ContainsAny(strings.TrimSuffix(line, "\n"), "\r\n") {
		return nil, errors.New("invalid transfer format")
	}
	if err := checkKeys(fields[1], fields[2]); err != nil {
		return nil, err
	}
	if response {
		sig, err := hex.DecodeString(fields[4])
		if err != nil || len(sig) != 64 || checkKeys(fields[1], fields[3]) != nil {
			return nil, errors.New("invalid signer key or signature format")
		}
	}
	return fields[1:], nil
}

func (m *model) loadTransfer() tea.Cmd {
	input := m.values[0]
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	m.cancel = cancel
	m.page = "running"
	if input == ":scan" {
		m.notice = "Scanning a QR code with zbarcam…"
	}
	return func() tea.Msg {
		defer cancel()
		line, err := readTransfer(ctx, input)
		return loaded{line, err}
	}
}

func (m *model) reviewTransfer(t loaded) tea.Cmd {
	m.cancel = nil
	m.notice = ""
	response := m.op.id != "offline-sign"
	fields, err := transferKeys(t.line, response)
	if t.err != nil {
		err = t.err
	}
	if err == nil && response && fields[2] != m.values[1] {
		err = errors.New("response does not match the pinned signer")
	}
	if err != nil {
		m.page = "output"
		m.body = clean(err.Error())
		return nil
	}
	m.transfer = strings.TrimSuffix(t.line, "\n")
	m.op.fields = keys
	m.values = fields[:2]
	if response {
		m.op.fields = []string{"Node key", "Rotation key", "Signer pin"}
		m.values = fields[:3]
	}
	if m.op.confirm == "" {
		return m.start()
	}
	m.page = "review"
	return nil
}

func (c config) bunker(ctx context.Context, id string, v []string, line string) result {
	switch id {
	case "request":
		return result{text: strings.Join([]string{transferTag, v[0], v[1]}, " ")}
	case "public", "init":
		return output(c.command(ctx, "bunker", id))
	}
	// Only the exact reviewed bytes reach the existing verify/sign/submit commands.
	tmp, err := os.CreateTemp("/dev/shm", "tailbunker-*")
	if err != nil {
		return result{err: err}
	}
	defer os.Remove(tmp.Name())
	_, err = io.WriteString(tmp, line+"\n")
	if err = errors.Join(err, tmp.Close()); err != nil {
		return result{err: err}
	}
	args := []string{"bunker", "sign", tmp.Name()}
	if id != "offline-sign" {
		args = []string{"bunker", id, tmp.Name(), v[2]}
	}
	cmd := c.command(ctx, args...)
	switch id {
	case "offline-sign":
		cmd.Stdin = strings.NewReader("SIGN\n")
	case "submit":
		cmd.Stdin = strings.NewReader("SUBMIT\n")
	}
	r := output(cmd)
	if r.err == nil && id == "offline-sign" {
		if _, err := transferKeys(r.text, true); err != nil || !strings.HasPrefix(r.text, line+" ") {
			return result{err: errors.New("unexpected signed response")}
		}
	}
	return r
}

func saveTransfer(path, line string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.WriteString(f, line+"\n")
	return errors.Join(err, f.Close())
}

// Two vertical modules per cell keep the symbol square on a typical terminal.
func renderQR(line string, width, height int) string {
	code, err := qrcode.New(line, qrcode.Medium)
	if err != nil {
		return err.Error()
	}
	grid := code.Bitmap()
	n := len(grid)
	if n+4 > width || (n+1)/2+2 > height {
		return fmt.Sprintf("QR needs %d columns × %d rows. Resize or press Esc.", n+4, (n+1)/2+2)
	}
	var b strings.Builder
	for y := 0; y < n; y += 2 {
		for x := 0; x < n; x++ {
			top, bottom := grid[y][x], y+1 < n && grid[y+1][x]
			switch {
			case top && bottom:
				b.WriteRune('█')
			case top:
				b.WriteRune('▀')
			case bottom:
				b.WriteRune('▄')
			default:
				b.WriteByte(' ')
			}
		}
		if y+2 < n {
			b.WriteByte('\n')
		}
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color("#000000")).Background(lipgloss.Color("#FFFFFF")).Render(b.String())
}
