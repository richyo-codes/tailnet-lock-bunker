package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type action struct {
	id, title, hint, confirm string
	fields                   []string
}

const registrationName = "Registration name"

var keys = []string{"Node key", "Rotation key"}
var history = action{"audit", "Local audit history", "Inspect this console's operation history.", "", nil}

var local = []action{
	{"status", "Lock status", "Read the current identity and Tailnet Lock state.", "", nil},
	{"pending", "Pending approvals", "Review peers filtered by Tailnet Lock.", "", nil},
	{"sign", "Sign device", "Enter both independently verified public keys.", "SIGN", keys},
	{id: "inventory", title: "Devices & history", hint: "View trusted signers, signed devices and activity logs."},
	{id: "setup", title: "Signer setup", hint: "Register a signer or run diagnostics."},
	{id: "recovery", title: "Backup & recovery", hint: "Check recovery readiness, back up, restore or replace a signer."},
}

var localMenus = map[string][]action{
	"inventory": {
		{"trusted", "Trusted signers", "List trusted public keys and their votes.", "", nil},
		{"visible", "Signed devices", "List visible peers with valid signatures.", "", nil},
		{"log", "Lock history", "Read the tailnet authority log.", "", nil},
		history,
	},
	"setup": {
		{"enroll", "Register signer", "Start interactive Tailscale registration.", "ENROLL", []string{registrationName}},
		{"doctor", "Diagnostics", "Reopen a copy of sealed state with networking disabled.", "", nil},
	},
	"recovery": {
		{"preflight", "Recovery preflight", "Check local state and whether another signer is listed.", "", nil},
		{"backup", "Encrypted backup", "Save a new age archive of the current signer.", "BACKUP", []string{"New archive path", "Age recipient"}},
		{"restore", "Restore backup", "Restore to a fresh tailnet-lock-state-NAME volume.", "RESTORE", []string{"Archive path", "Identity file", "New volume"}},
		{"recover", "Enroll replacement", "Verify another signer first. Archive current state and enroll a new identity.", "RECOVER", []string{"New archive path", "Age recipient", "New volume", registrationName}},
	},
}

type peer struct{ DNSName, NodeKey string }
type inventory struct {
	SchemaVersion, PublicKey, NodeKey string
	Enabled, NodeKeySigned            bool
	FilteredPeers, VisiblePeers       []peer
	TrustedKeys                       []struct {
		Public string
		Votes  int
		Meta   map[string]string
	}
}
type result struct {
	text  string
	peers []peer
	err   error
}

func statusView(id string, raw []byte) result {
	var st inventory
	if err := json.Unmarshal(raw, &st); err != nil {
		return result{err: fmt.Errorf("reading lock status: %w", err)}
	}
	if st.SchemaVersion != "1" {
		return result{err: errors.New("expected Tailscale lock status schema 1")}
	}
	// Match the recovery preflight's definition of an independent signer.
	signers := st.TrustedKeys[:0]
	trusted := false
	for _, k := range st.TrustedKeys {
		if k.Votes > 0 && k.Meta["purpose"] != "pre-auth key" && k.Public != "" {
			signers = append(signers, k)
			trusted = trusted || k.Public == st.PublicKey
		}
	}
	var b strings.Builder
	switch id {
	case "pending":
		if !st.Enabled {
			return result{err: errors.New("Tailnet Lock is disabled")}
		}
		if len(st.FilteredPeers) > 0 {
			return result{peers: st.FilteredPeers}
		}
		return result{text: "No filtered peers in this snapshot."}
	case "visible":
		for _, p := range st.VisiblePeers {
			fmt.Fprintf(&b, "%s\n%s\n\n", p.DNSName, p.NodeKey)
		}
	case "trusted":
		for _, k := range signers {
			fmt.Fprintf(&b, "%s\nVotes  %d\n\n", k.Public, k.Votes)
		}
	default:
		fmt.Fprintf(&b, "Lock enabled     %t\nNode signed      %t\nSigner trusted   %t\n", st.Enabled, st.NodeKeySigned, trusted)
		fmt.Fprintf(&b, "Trusted signers  %d\nSigned peers     %d\nFiltered peers   %d\n", len(signers), len(st.VisiblePeers), len(st.FilteredPeers))
		fmt.Fprintf(&b, "\nLocal signing key\n%s\n\nLocal node key\n%s", st.PublicKey, st.NodeKey)
	}
	if b.Len() == 0 {
		return result{text: "No entries in this snapshot."}
	}
	return result{text: b.String()}
}

func arguments(id string, v []string) []string {
	switch id {
	case "pending", "visible", "trusted", "status":
		return []string{"status", "--json=1"}
	case "backup":
		return []string{id, v[0], "--recipient", v[1]}
	case "restore":
		return []string{id, v[0], "--identity", v[1], "--new-volume", v[2]}
	case "recover":
		return []string{id, v[0], "--recipient", v[1], "--new-volume", v[2], "--enroll"}
	default:
		return append([]string{id}, v...)
	}
}

func (c config) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.Container, args...)
	cmd.Env = append(os.Environ(), "SIGNER_HOSTNAME="+c.SignerHostname, "RELAY_HOSTNAME="+c.RelayHostname)
	return cmd
}

func output(cmd *exec.Cmd) result {
	var stderr strings.Builder
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		return result{err: fmt.Errorf("%w\n%s", err, strings.TrimSpace(stderr.String()))}
	}
	return result{text: strings.TrimSpace(string(data))}
}

func (c config) execute(ctx context.Context, id string, v []string) result {
	if id == "audit" {
		data, err := os.ReadFile(c.Audit)
		if errors.Is(err, os.ErrNotExist) {
			return result{text: "No operations recorded yet."}
		}
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		var b strings.Builder
		for i := len(lines) - 1; i >= 0; i-- {
			var e event
			if json.Unmarshal([]byte(lines[i]), &e) != nil {
				b.WriteString("Unreadable entry\n")
				continue
			}
			fmt.Fprintf(&b, "%s  %s  %s  %s  %s\n", e.Time, e.Mode, e.Action, e.Outcome, e.Fingerprint)
		}
		return result{text: b.String(), err: err}
	}
	args := arguments(id, v)
	res := output(c.command(ctx, args...))
	if res.err == nil && args[0] == "status" {
		return statusView(id, []byte(res.text))
	}
	return res
}

type event struct{ Time, Mode, Action, Outcome, Fingerprint string }

func (c config) record(id, outcome, node string) error {
	e := event{Time: time.Now().UTC().Format(time.RFC3339), Mode: c.Mode, Action: id, Outcome: outcome}
	if node != "" {
		e.Fingerprint = fmt.Sprintf("%x", sha256.Sum256([]byte(node)))[:16]
	}
	if err := os.MkdirAll(filepath.Dir(c.Audit), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(c.Audit, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(e)
	return errors.Join(err, f.Close())
}

func (m *model) start() tea.Cmd {
	c, id, v := m.cfg, m.op.id, m.values
	c.Mode = m.mode()
	node := ""
	if id == "sign" || id == "request" || id == "offline-sign" || id == "submit" || id == "verify" {
		node = v[0]
	}
	if id != "audit" {
		if err := c.record(id, "started", node); err != nil {
			m.notice = "Audit unavailable: " + err.Error()
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	m.cancel = cancel
	m.page = "running"
	m.notice = ""
	finish := func(r result) tea.Msg {
		cancel()
		if id != "audit" {
			outcome := "completed"
			if r.err != nil {
				outcome = "failed"
			}
			if err := c.record(id, outcome, node); err != nil {
				r.text += "\nAudit write failed: " + err.Error()
			}
		}
		return r
	}
	if id == "enroll" || id == "recover" {
		c.SignerHostname = v[len(v)-1]
		return tea.ExecProcess(c.command(ctx, arguments(id, v[:len(v)-1])...), func(err error) tea.Msg { return finish(result{err: err}) })
	}
	if id == "relay" {
		return tea.ExecProcess(c.command(ctx, "bunker", "relay"), func(err error) tea.Msg { return finish(result{err: err}) })
	}
	if id != "audit" && (c.Mode == "Offline" || c.Mode == "Relay") {
		line := m.transfer
		return func() tea.Msg { return finish(c.bunker(ctx, id, v, line)) }
	}
	return func() tea.Msg { return finish(c.execute(ctx, id, v)) }
}
