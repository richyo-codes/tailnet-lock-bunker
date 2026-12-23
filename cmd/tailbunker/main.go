// TailBunker is an operator console. Opening it never starts a signer.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"tailscale.com/types/key"
	"tailscale.com/util/dnsname"
)

type config struct {
	Mode           string
	Container      string
	SignerHostname string
	RelayHostname  string
	Audit          string
}

func settings() (config, error) {
	exe, err := os.Executable()
	if err != nil {
		return config{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return config{}, err
	}
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	c := config{Mode: "Local", Container: filepath.Join(filepath.Dir(exe), "container"), Audit: filepath.Join(state, "tailbunker", "audit.jsonl")}
	path := flag.String("config", "", "JSON configuration file")
	mode := flag.String("mode", "", "starting mode")
	wrapper := flag.String("container", "", "path to the trusted container launcher")
	flag.Parse()
	if flag.NArg() != 0 {
		return c, errors.New("unexpected argument, see -help")
	}
	if *path != "" {
		data, err := os.ReadFile(*path)
		if err != nil {
			return c, err
		}
		if err = json.Unmarshal(data, &c); err != nil {
			return c, err
		}
	}
	if *wrapper != "" {
		c.Container = *wrapper
	}
	if *mode != "" {
		c.Mode = *mode
	}
	c.Container, err = filepath.Abs(c.Container)
	if err != nil {
		return c, err
	}
	for env, dest := range map[string]*string{"SIGNER_HOSTNAME": &c.SignerHostname, "RELAY_HOSTNAME": &c.RelayHostname} {
		if v := os.Getenv(env); v != "" {
			*dest = v
		}
		if *dest != "" {
			if err := dnsname.ValidLabel(*dest); err != nil {
				return c, fmt.Errorf("%s: %w", env, err)
			}
		}
	}
	if c.SignerHostname == "" {
		c.SignerHostname = "tailnet-lock-signer"
	}
	if c.RelayHostname == "" {
		c.RelayHostname = "tailnet-lock-relay"
	}
	return c, nil
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || unicode.IsPrint(r) {
			return r
		}
		return '�'
	}, s)
}

func checkKeys(node, rotation string) error {
	var n key.NodePublic
	var r key.TLPublic
	if n.UnmarshalText([]byte(node)) != nil || n.IsZero() || n.String() != node {
		return errors.New("enter a full nonzero nodekey: value")
	}
	if r.UnmarshalText([]byte(rotation)) != nil || r.IsZero() || r.CLIString() != rotation {
		return errors.New("enter a full nonzero tlpub: rotation key")
	}
	return nil
}

func run() error {
	c, err := settings()
	if err != nil {
		return err
	}
	m := newModel(c)
	if !strings.EqualFold(c.Mode, m.mode()) {
		return fmt.Errorf("unknown mode %q", c.Mode)
	}
	_, err = tea.NewProgram(m).Run()
	return err
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
