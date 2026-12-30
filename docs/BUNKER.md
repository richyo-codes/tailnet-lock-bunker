# Experimental offline signing over USB

**Lab use only.** A native Tailscale authority has accepted a test signature
and a subsequent rotation locally. Live acceptance of a submission by a
separate relay is unverified. Keep independent recovery signers. Do not
grant this experimental key authority over a production tailnet.

The offline machine creates its own TPM-sealed Tailnet Lock key. It does
not join the tailnet. The online machine runs a separate, ordinary tsnet
node. Its control connection submits a signed response using the unstable
Tailscale v1.106.4 Noise transport. Control may reject this separation.
The stock CLI combines signing and submission and lacks this detached flow.

## Build and provision

Build on a trusted Linux host for the target platform with Go 1.27.4.
Verify the binary against a trusted build before running it offline.

```sh
go mod verify
go test ./...
CGO_ENABLED=0 go build -o bin/bunker ./cmd/bunker
```

Keep the offline machine physically disconnected. Use a protected **local**
directory on the offline machine. Do not put the state on removable media.

```sh
umask 077
./bin/bunker init "$HOME/bunker-keys"
./bin/bunker public "$HOME/bunker-keys"
```

The printed tlpub key is the public signer pin. Compare it independently on
both machines and keep it in inventory. Use an existing trusted signer in a
disposable locked tailnet to run `./signer add tlpub:...` for that key.
A trusted key grants broad Tailnet Lock authority even though the tool only
offers node signing. Use one key per tailnet. The key is unsealed in RAM while
signing. TPM loss requires replacement through another trusted signer.

On the online machine, create a separate local directory for the relay.
Its ordinary tsnet credentials use file storage. Protect the directory and
use encrypted storage. Never point this command at signer state.

```sh
umask 077
mkdir -m 700 "$HOME/lock-relay"
./bin/bunker relay "$HOME/lock-relay"
```

To customize the relay's Tailscale device name, run
`export RELAY_HOSTNAME=example-relay` before starting the relay. Use the same
setting for every `relay` and `submit` invocation, including through
`./container bunker`. The default is `tailnet-lock-relay`. Use a single DNS
label of up to 63 letters, digits or hyphens, starting and ending with a
letter or digit.

Follow the login URL and authorize the relay as an ordinary node via a
surviving signer. Never add its tlpub to the trusted signing keys.

## Terminal transfers

Start the [console](../README.md#terminal-console) with `-mode Relay` on the
online host and `-mode Offline` on the disconnected host. Tab switches modes.
The mode selector controls which commands are available. Keep the offline
host physically disconnected. Prepare its Docker images before disconnecting.

1. In Relay, choose **Create request** and enter the two public keys.
   Press **r** to display a QR or **s** to save a new transfer file.
2. In Offline, choose **Sign request**. Enter `:scan` to read one QR from
   the default camera using `zbarcam` (optional ZBar tools), paste a transfer
   line or enter its local file path. Independently compare both full keys
   before typing `SIGN`. Press **r** or **s** for the response.
3. In Relay, choose **Verify response** or **Submit response** and supply the
   independently recorded signer pin. Submission requires typing `SUBMIT`.
   Verify authorization on the target device.

Use a color terminal with square half-block glyphs. Enlarge it when prompted
to fit the entire symbol. QR transfers use the same reusable authorization
format as files. Anyone who photographs the response can retain it.

## Transfer one request

Use dedicated removable media. Disable automount and autorun. Mount with
nodev,nosuid,noexec where supported. USB controllers and filesystem parsers
remain an attack surface. Never run commands or binaries from the transfer
drive. Work in fresh local directories and copy only the named text files.
Never redirect output into paths supplied by removable media.

1. **Online**. Obtain the exact node and rotation keys from the requesting
   device. Generate a request, substituting both full public keys.

   ```sh
   ./bin/bunker request nodekey:... tlpub:... > request.transfer
   ```

2. **Offline**. Copy the request to the disconnected machine. Verify both
   displayed keys against the requesting device through a separate trusted
   channel. A request alone proves nothing. Type SIGN only if both match.

   ```sh
   ./bin/bunker sign "$HOME/bunker-keys" request.transfer > response.transfer
   ```

3. **Online**. Carry back only the response. Use the previously recorded
   offline public key as the pin. Compare both displayed keys again.
   Type SUBMIT only for the intended device.

   ```sh
   pin='tlpub:...'
   ./bin/bunker verify response.transfer "$pin"
   ./bin/bunker submit response.transfer "$pin" "$HOME/lock-relay"
   ```

4. Confirm actual authorization with `tailscale lock status` on the target
   device. If control refuses the relay, retain the error and use a regular
   trusted signer. Never move the offline key to the relay.

The transfer format is a single bounded ASCII line containing a version,
node key and rotation key. Responses append the signer public key and native
signature. The signature covers Tailscale's direct authorization fields.
There is no expiry, nonce, hostname or tailnet binding. Treat signed responses
as reusable authorizations. The offline tool has no current trust or revocation
information. It cannot perform live maintenance, removal or recovery. The
Docker volume recovery commands apply only to the regular on-demand signer.

For testing, `BUNKER_TEST_TPM=1 go test -count=1 ./cmd/bunker` opts into a real
TPM round trip using a temporary key directory. Default Go tests require
neither TPM access nor a live control plane.

On Linux with Go, Python 3 and `swtpm` installed, run `./tests/test-swtpm` to
exercise key creation, refusal to overwrite and reopening on a disposable
TPM 2.0. CI runs this check before packaging. The test vendors dependencies
in a temporary directory and replaces Tailscale's Linux device opener there
with a Unix socket connection to the emulator. It exercises the sealed store
while leaving hardware device access to the opt-in test above.

## GitHub builds and releases

The GitHub Actions CI run provides a `bunker-linux-binaries` artifact
containing Linux amd64 and arm64 archives. Choose `tailnet-lock-bunker-*` for
the standalone Go `bunker` executable or `tailbunker-*` for the terminal
console, launchers and Docker build files.

Pushing a `vMAJOR.MINOR.PATCH` tag to GitHub runs the same checks and creates a
GitHub Release with all four archives and `SHA256SUMS`. To check a download, place
the checksum file next to the archives and run
`sha256sum --ignore-missing -c SHA256SUMS`.

CI builds and smoke-tests both Docker targets locally on the runner. The
`bunker` image packages the compiled Go executable in a scratch image, with
the Go toolchain in the build stage. Registry publication is a separate
follow-up.
