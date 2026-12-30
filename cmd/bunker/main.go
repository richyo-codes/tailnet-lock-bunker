// Experimental USB transport for direct Tailnet Lock node signatures.
package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tailscale.com/feature"
	_ "tailscale.com/feature/tpm"
	"tailscale.com/ipn"
	"tailscale.com/ipn/store"
	"tailscale.com/tailcfg"
	"tailscale.com/tka"
	"tailscale.com/tsnet"
	"tailscale.com/types/key"
	"tailscale.com/types/logger"
	"tailscale.com/util/dnsname"
)

const tag = "tailnet-lock-direct-v1"
const slot ipn.StateKey = "bunker-signing-key"

type request struct {
	node     key.NodePublic
	rotation key.TLPublic
}

func parse(n, r string) (request, error) {
	var q request
	if q.node.UnmarshalText([]byte(n)) != nil || q.node.IsZero() || n != q.node.String() ||
		q.rotation.UnmarshalText([]byte(r)) != nil || q.rotation.IsZero() || r != q.rotation.CLIString() {
		return q, errors.New("expected canonical nonzero nodekey and tlpub rotation key")
	}
	return q, nil
}

func (q request) text() string { return tag + " " + q.node.String() + " " + q.rotation.CLIString() }

func (q request) direct(signer key.TLPublic) (tka.NodeKeySignature, error) {
	pub, err := q.node.MarshalBinary()
	return tka.NodeKeySignature{SigKind: tka.SigDirect, KeyID: signer.KeyID(), Pubkey: pub, WrappingPubkey: q.rotation.Verifier()}, err
}

func (q request) sign(k key.TLPrivate) (string, error) {
	s, err := q.direct(k.Public())
	if err != nil {
		return "", err
	}
	sig, err := k.SignNKS(s.SigHash())
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s %s %x", q.text(), k.Public().CLIString(), sig), nil
}

func read(path string, count int) (request, []string, error) {
	f, err := os.Open(path)
	if err != nil {
		return request{}, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return request{}, nil, errors.New("expected regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, 1025))
	if err != nil {
		return request{}, nil, err
	}
	fields := strings.Split(strings.TrimSuffix(string(b), "\n"), " ")
	if len(b) > 1024 || len(fields) != count || fields[0] != tag {
		return request{}, nil, errors.New("invalid transfer file")
	}
	q, err := parse(fields[1], fields[2])
	return q, fields[3:], err
}

func (q request) verify(extra []string, pin string) (key.TLPublic, tka.NodeKeySignature, error) {
	var k key.TLPublic
	if k.UnmarshalText([]byte(pin)) != nil || k.IsZero() || k.CLIString() != pin || extra[0] != pin {
		return k, tka.NodeKeySignature{}, errors.New("unexpected signer")
	}
	s, err := q.direct(k)
	if err != nil {
		return k, s, err
	}
	sig, err := hex.DecodeString(extra[1])
	h := s.SigHash()
	if err != nil || !ed25519.Verify(k.Verifier(), h[:], sig) {
		return k, s, errors.New("invalid signature")
	}
	s.Signature = sig
	return k, s, nil
}

func openKey(dir string, create bool) (key.TLPrivate, error) {
	var k key.TLPrivate
	if !feature.TPMAvailable() {
		return k, errors.New("TPM 2.0 required")
	}
	path, err := filepath.Abs(filepath.Join(dir, "bunker.state"))
	if err != nil {
		return k, err
	}
	_, err = os.Stat(path)
	if create && !errors.Is(err, os.ErrNotExist) {
		return k, errors.New("use a fresh key directory")
	}
	if !create && err != nil {
		return k, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return k, err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return k, err
	}
	defer os.Remove(lock.Name())
	defer lock.Close()
	if create {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			return k, errors.New("state exists")
		}
	}
	db, err := store.New(logger.Discard, store.TPMPrefix+path)
	if err != nil {
		return k, err
	}
	if create {
		k = key.NewTLPrivate()
		data, err := k.MarshalText()
		if err != nil {
			return k, err
		}
		if err := db.WriteState(slot, data); err != nil {
			return k, err
		}
	}
	data, err := db.ReadState(slot)
	if err != nil {
		return k, err
	}
	if k.UnmarshalText(data) != nil || k.IsZero() {
		return k, errors.New("invalid stored key")
	}
	return k, nil
}

func confirm(q request, action string) error {
	fmt.Fprintf(os.Stderr, "Node     %s\nRotation %s\nVerify BOTH keys independently. Type %s to proceed: ", q.node.String(), q.rotation.CLIString(), action)
	var answer string
	if _, err := fmt.Scanln(&answer); err != nil || answer != action {
		return errors.New("cancelled")
	}
	return nil
}

func submit(ctx context.Context, rt http.RoundTripper, our key.NodePublic, s tka.NodeKeySignature) error {
	data, err := json.Marshal(tailcfg.TKASubmitSignatureRequest{Version: tailcfg.CurrentCapabilityVersion, NodeKey: our, Signature: s.Serialize()})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://unused/machine/tka/sign", bytes.NewReader(data))
	if err != nil {
		return err
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("control rejected submission: HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(&tailcfg.TKASubmitSignatureResponse{})
}

func relay(dir string, signer key.TLPublic, s tka.NodeKeySignature) error {
	hostname := os.Getenv("RELAY_HOSTNAME")
	if hostname == "" {
		hostname = "tailnet-lock-relay"
	}
	if err := dnsname.ValidLabel(hostname); err != nil {
		return fmt.Errorf("invalid RELAY_HOSTNAME: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	srv := &tsnet.Server{Dir: dir, Hostname: hostname, UserLogf: func(f string, a ...any) { fmt.Fprintf(os.Stderr, f+"\n", a...) }}
	defer srv.Close()
	if _, err := srv.Up(ctx); err != nil {
		return err
	}
	lc, err := srv.LocalClient()
	if err != nil {
		return err
	}
	st, err := lc.TailnetLockStatus(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Relay:", st.PublicKey.CLIString())
	if signer.IsZero() {
		return nil
	}
	if !st.Enabled || !st.NodeKeySigned || st.NodeKey == nil {
		return errors.New("relay must be an authorized node on a locked tailnet")
	}
	trusted := false
	for _, k := range st.TrustedKeys {
		if k.Key == st.PublicKey {
			return errors.New("use a relay without signing authority")
		}
		if k.Key == signer {
			trusted = true
		}
	}
	if !trusted {
		return errors.New("offline signer is not trusted on this tailnet")
	}
	rt, ok := srv.Sys().NoiseRoundTripper.GetOK()
	if !ok {
		return errors.New("control transport unavailable")
	}
	return submit(ctx, rt, *st.NodeKey, s)
}

func run(a []string) error {
	switch {
	case len(a) == 2 && (a[0] == "init" || a[0] == "public"):
		k, err := openKey(a[1], a[0] == "init")
		if err != nil {
			return err
		}
		fmt.Println(k.Public().CLIString())
	case len(a) == 3 && a[0] == "request":
		q, err := parse(a[1], a[2])
		if err != nil {
			return err
		}
		fmt.Println(q.text())
	case len(a) == 3 && a[0] == "sign":
		q, _, err := read(a[2], 3)
		if err != nil {
			return err
		}
		if err := confirm(q, "SIGN"); err != nil {
			return err
		}
		k, err := openKey(a[1], false)
		if err != nil {
			return err
		}
		line, err := q.sign(k)
		if err != nil {
			return err
		}
		fmt.Println(line)
	case len(a) == 2 && a[0] == "relay":
		return relay(a[1], key.TLPublic{}, tka.NodeKeySignature{})
	case len(a) == 3 && a[0] == "verify" || len(a) == 4 && a[0] == "submit":
		q, extra, err := read(a[1], 5)
		if err != nil {
			return err
		}
		k, s, err := q.verify(extra, a[2])
		if err != nil {
			return err
		}
		if a[0] == "verify" {
			fmt.Println(q.text())
			return nil
		}
		if err := confirm(q, "SUBMIT"); err != nil {
			return err
		}
		return relay(a[3], k, s)
	default:
		return errors.New("usage: bunker init DIR | public DIR | request NODE ROTATION | sign DIR REQUEST | verify RESPONSE SIGNER | relay DIR | submit RESPONSE SIGNER DIR")
	}
	return nil
}
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
