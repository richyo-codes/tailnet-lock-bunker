# Tailnet Lock Bunker

**Keep Tailnet Lock signing authority off your everyday devices.** Approve
new devices from a dedicated Linux machine and limit how often your signing
key is in use.

The signer joins your tailnet with its own identity. The host needs no
Tailscale installation or enrollment. Each operation runs in a disposable
Docker container. When it exits, Docker removes the container and keeps
the signer’s TPM-protected state in a persistent volume.

[Install](#install) · [Register a signer](#first-use) · [Approve a device](#approve-a-device) · [Recovery](docs/RECOVERY.md)

![Tailnet Lock Bunker showing the recovery menu, signer status and a simulated device approval](docs/terminal-demo.gif)

## Key features

- **On-demand signing.** Run Tailscale only when needed, with no persistent
  daemon or published ports on the host.
- **Terminal review.** Check signer trust, inspect pending devices and
  compare both public keys before confirming a signature.
- **Encrypted backups.** Protect signer state and lock history with age.
  Restore on the original TPM or [plan for a replacement](docs/RECOVERY.md#tpm-cleared-or-replaced).
- **Experimental offline signing.** In [Bunker Mode](docs/BUNKER.md), the
  signing machine never joins the tailnet. A separate online relay carries
  requests and responses over QR or USB. Live relay submission is unverified.
  Use this mode only on a test tailnet.

## Install

For the regular signer, use a trusted Linux machine with a local Docker
Engine and TPM 2.0. Check that Docker targets the intended host and that
its TPM device exists.

```sh
docker context show
ls -l /dev/tpmrm0
```

Choose a [release](https://github.com/richyo-codes/tailnet-lock-bunker/releases)
for your CPU. Use `amd64` for x86-64 or `arm64` for AArch64. The examples
below use `amd64`. Replace `VERSION` with the full release tag, including
the leading `v`. Verify downloads against the same release’s `SHA256SUMS`.

### Linux packages

Download the RPM or DEB and `IMAGES.txt` from the same release. Run the
install command for your distribution.

```sh
# Fedora or Red Hat Enterprise Linux
sudo dnf install ./tailbunker-linux-amd64-VERSION.rpm

# Debian
sudo apt install ./tailbunker-linux-amd64-VERSION.deb
```

Packages are unsigned. Fedora 45 can reject unsigned packages with direct
`rpm -i`. Follow your site’s signing policy. Installation starts no service
and performs no enrollment.

Pull the pinned images and open the console.

```sh
tailbunker-container pull ./IMAGES.txt
tailbunker
```

To build images locally instead, run `tailbunker-container build`. The
standalone offline CLI is `tailbunker-bunker`.

### Linux archive

The console archive includes `IMAGES.txt`. Keep the launchers and binary
together in the extracted directory.

```sh
tar -xzf tailbunker-linux-amd64-VERSION.tar.gz
cd tailbunker
./container pull
./tailbunker
```

### Source checkout

Build the images locally. The last command requires Go to run the console.
For a [Docker-only workflow](docs/DOCKER.md), use `./container` directly.

```sh
./container build
./tests/test-container
go run ./cmd/tailbunker -container ./container
```

## First use

**Registration gives the signer a device identity. Granting signing
authority is a separate step.** If you already enrolled this signer, open
**Local → Lock status** before attempting registration again.

1. Open **Local → Signer setup → Register signer**. Press ↓ for another
   suggested name, ↑ to revisit one, or edit the name. Press Enter to
   review, then type `ENROLL` and press Enter.
2. Open the login URL in a trusted browser within five minutes. Complete
   any required device approval. If Tailnet Lock is already enabled, have
   an existing trusted signer verify and sign this new node.
   If Tailnet Lock is off, follow [Tailscale’s initialization guide](https://tailscale.com/docs/features/tailnet-lock)
   and include this signer during setup, then skip to step 4.
3. Open **Local → Lock status**. Independently verify the full **Local
   signing key** (`tlpub:…`). On an existing trusted signer, run
   `tailscale lock add tlpub:…` with that verified key.
4. Recheck **Lock status**. Confirm that **Lock enabled**, **Node signed**
   and **Signer trusted** all show `true`.

Keep an independent signer on separate hardware and store disablement
secrets offline. Avoid ephemeral enrollment for a persistent signer.

## Approve a device

1. Open **Local → Pending approvals** and select the device. This list
   includes filtered peers, which can have invalid signatures.
2. Enter the rotation key. Compare the **full node key and rotation key**
   with the requesting device through an independent channel. A familiar
   hostname alone is insufficient.
3. If both match, type `SIGN` and press Enter. Otherwise press Esc.
4. Confirm access on the requesting device.

Use **Local → Sign device** to enter both public keys manually.

## Terminal console

Opening the console starts no signer. Status and peer listings start a
disposable signer on demand. Use ↑/↓ to select, Enter to open, Esc to go
back, Tab to switch between **Local**, **Offline** and **Relay**, and q
to quit from a menu.

| Local submenu | Operations |
| --- | --- |
| Devices & history | Trusted signers, signed devices, lock history and local audit history |
| Signer setup | Register signer and diagnostics |
| Backup & recovery | Recovery preflight, encrypted backup, restore backup and enroll replacement |

### Settings and audit log

Create a settings file and pass `-config /path/to/settings.json` to load
it at startup. Omit `SignerHostname` to start registration with a random name.

```json
{
  "Mode": "Local",
  "SignerHostname": "example-signer",
  "RelayHostname": "example-relay"
}
```

`SIGNER_HOSTNAME` and `RELAY_HOSTNAME` override the file. Names can contain
up to 63 ASCII letters, digits or hyphens and must start and end with a
letter or digit. The CLI defaults to `tailnet-lock-signer` for enrollment.
Changing the name leaves the volume unchanged. If you override `Container`,
use a trusted absolute launcher path.

The console records operations, outcomes and short node key fingerprints
in `$XDG_STATE_HOME/tailbunker/audit.jsonl`, normally
`~/.local/state/tailbunker/audit.jsonl`. An interrupted operation may leave
a start record without an outcome. Check status before retrying.

## Command line

Use `tailbunker-container` after package installation or `./container`
from the archive or source directory.

```sh
tailbunker-container status
tailbunker-container log
# Substitute independently verified public keys.
tailbunker-container sign nodekey:... tlpub:...
```

For CLI enrollment, run `tailbunker-container enroll` and follow the same
[authorization steps](#first-use). The launcher also supports `init`, `add`,
`remove` and `revoke-keys`. Use only public keys in arguments. Keep secrets out of shell history and terminal
recordings. See [where Tailscale runs](docs/DOCKER.md#where-tailscale-runs).

## Maintenance and recovery

**The TPM alone cannot recover a deleted signer volume.** Keep the original
TPM and the `tailnet-lock-state` volume or a usable backup. Before firmware
updates, disk changes or Docker cleanup, review
[what to preserve](docs/RECOVERY.md#what-to-preserve-and-protect).
Reserve the volume for this signer. Never share it with other services.

- Use **Local → Backup & recovery → Encrypted backup**. Test
  [restoration](docs/DOCKER.md#backup-restore-and-replacement) offline on
  the original TPM. Regular signer backups exclude offline keys and relay state.
- If status fails, check connectivity, node expiry, the Docker context,
  volume and TPM access. Never prune the volume or clear the TPM to
  troubleshoot. After an interruption, check `docker ps` and stop
  `tailnet-lock-signer` if needed. Only one session can use the signer at a time.
- If a volume or backup was copied, follow the [incident response guide](docs/RECOVERY.md#if-someone-steals-the-volume).
  TPM encryption protects state at rest. A compromised host or Docker
  administrator can bypass [console confirmation](docs/RECOVERY.md#human-approval-before-signing).
  The [roadmap](ROADMAP.md) covers independent human approval.

<details>
<summary>Direct signer maintenance commands</summary>

From the archive or source directory, direct `./signer` maintenance
requires Python 3.10+ and age 1.3+ for backups and restores. The
`./container` workflow runs these tools inside Docker.

| Command | Effect |
| --- | --- |
| `./signer doctor` | Test a copy of sealed state offline |
| `./signer identity` | Print a public JSON inventory record |
| `./signer preflight` | Check the TPM, signing status and another listed signer |
| `./signer backup` | Encrypt state and history |
| `./signer restore` | Restore to a fresh volume and run diagnostics |
| `./signer recover` | Archive the old volume and enroll a replacement with explicit consent |

Append `--help` to a maintenance command for its arguments.

</details>

## Local checks

From a source checkout with Go, ShellCheck, Python, age and Docker installed,
run the following checks. The container tests expect locally built images.
Never commit signer state, transfers, backups or credentials.

```sh
go test -mod=readonly ./...
shellcheck signer container tests/test-container tests/test-offline scripts/package-linux
python3 -B -m unittest discover -s tests -v
./tests/test-container
./tests/test-offline
```

This independent project is licensed under [AGPL-3.0-only](LICENSE).
Test on disposable infrastructure before relying on it for recovery.
