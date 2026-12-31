# Tailnet Lock Bunker

**Limit exposure of your Tailnet Lock signing key.** Use a dedicated Linux
machine to approve new nodes and keep signing authority off the
always-connected devices you use every day.

- **On-demand Docker signer.** The signer is an enrolled tailnet node with
  its own identity. It connects only when you run a command. The host
  needs no Tailscale installation or enrollment.
- **Offline Bunker Mode (experimental).** The signing machine stays
  disconnected and never joins the tailnet. A separate online node relays
  signatures without holding the signing key. [Live relay submission is
  still unverified](docs/BUNKER.md). Use this mode only on a test tailnet.

![Tailnet Lock Bunker demo showing the recovery menu and a simulated device approval](docs/terminal-demo.gif)

## Key features

- **Disposable containers.** Docker removes the container after each
  operation. No persistent Tailscale service or published ports.
- **TPM 2.0 protection.** Store signer state in a persistent Docker volume.
  The host TPM protects the key needed to decrypt it.
- **Terminal review.** Inspect pending devices, compare node and rotation
  keys, and confirm each signature from the [console](#terminal-console).
- **Encrypted backups.** Save signer state and history with age. Restore on
  the original TPM or [plan for replacement](docs/RECOVERY.md) if it fails.
- **QR and USB transfers.** Carry requests and signed responses between
  the relay and the offline signer in Bunker Mode.

[First use](#first-use) · [Docker setup](docs/DOCKER.md) · [Recovery](docs/RECOVERY.md)

## Linux packages

Choose the release file for your CPU (`amd64` for x86-64 or `arm64` for
AArch64). Verify it against the release's `SHA256SUMS` before installing.
Replace `VERSION` with the full tag including the leading `v`.

```sh
# Fedora or Red Hat Enterprise Linux
sudo dnf install ./tailbunker-linux-amd64-VERSION.rpm

# Debian
sudo apt install ./tailbunker-linux-amd64-VERSION.deb
```

For Docker operations, download and verify `IMAGES.txt` from the same
release. With a local Docker Engine running, use `tailbunker-container pull
./IMAGES.txt` or build locally with `tailbunker-container build`. Start
the console with `tailbunker`. The standalone offline CLI is
`tailbunker-bunker`.

Installation starts no service and performs no enrollment. Packages are
unsigned. Use DNF on Fedora 45, where direct `rpm -i` can reject unsigned
packages. Follow your site's package signing policy.

## Docker-only workflow

From a verified Linux release bundle, run [`./container pull`](docs/DOCKER.md#use-release-images)
to install the pinned images. From a source checkout, run `./container build`
and `./tests/test-container`. Go, Python and age run inside the containers.
See [where Tailscale runs](docs/DOCKER.md#where-tailscale-runs)
for the commands each operation uses.

## Terminal console

From a Linux release, extract `tailbunker-linux-ARCH-VERSION.tar.gz`, enter
the `tailbunker` directory, run `./container pull` and start `./tailbunker`.
Keep the launchers alongside the binary. For a source checkout, build
the Docker images with `./container build`, then run
`go run ./cmd/tailbunker -container ./container` from this checkout.

The console starts idle. Use ↑/↓ to select, Enter to open, Esc to go back
one level, Tab to switch modes and q to quit from a menu.

In **Local**, check lock status, review pending approvals or sign a device
directly. The three submenus group less frequent operations.

| Menu | Operations |
| --- | --- |
| Devices & history | Trusted signers, signed devices, lock history and local audit history |
| Signer setup | Registration and diagnostics |
| Backup & recovery | Recovery preflight, encrypted backup, restore and replacement enrollment |

Status and peer listings start a disposable signer on demand.
**Pending approvals** lists filtered peers,
which can include invalid signatures. Verify the complete node and rotation
keys with the requesting device before typing `SIGN`.

Registration and replacement enrollment suggest a name like
`quiet-falcon-482`. Press ↓ for another suggestion or ↑ to revisit one.
You can edit any name. Enter takes you to review. Set `SignerHostname`
in the JSON file or export `SIGNER_HOSTNAME` to start with a preferred name.

Pass `-config /path/to/settings.json` for persistent settings. For example,

```json
{
  "Mode": "Local",
  "Container": "/opt/tailbunker/container",
  "RelayHostname": "example-relay"
}
```

Use a trusted launcher path. The hostname environment variables override
the file. The console records operations, outcomes and short node key
fingerprints in `$XDG_STATE_HOME/tailbunker/audit.jsonl` (default
`~/.local/state/tailbunker/audit.jsonl`). An interrupted operation can leave
a start record without an outcome. Check current status before retrying.

## First use

Use a trusted Linux Docker host with TPM 2.0 at `/dev/tpmrm0`. Check your Docker
context first. The device and volume belong to the Docker daemon's host.
Use the same host, TPM and volume for every session. Avoid ephemeral enrollment.

```sh
docker context show
ls -l /dev/tpmrm0
./signer enroll
./signer status
```

To choose the Tailscale device name at enrollment, use
`SIGNER_HOSTNAME=example-signer ./signer enroll` or
`SIGNER_HOSTNAME=example-signer ./container enroll`. Recovery with `--enroll`
also honors this setting. The default is `tailnet-lock-signer`.
Use up to 63 ASCII letters, digits or hyphens, starting and ending with a
letter or digit. The name is independent of the state volume.

Open the login URL in a trusted browser. Enrollment allows five minutes.
If your tailnet requires admin approval or already uses Tailnet Lock, approve
the device and have an existing signer verify and sign its node key using the
command provided in the admin console. Retry status after approval. To grant
signing authority, verify this node's tlpub key from status out of band and run
`tailscale lock add tlpub:...` on an existing trusted signer. Check status again.

If Tailnet Lock is off, review the [initialization and recovery guide](https://tailscale.com/docs/features/tailnet-lock)
before enabling it. Use independent signers and store disablement secrets offline.
`./signer init` accepts the usual Tailscale lock init arguments. Enrollment alone
does not enable Tailnet Lock.

## Routine operation

```sh
./signer status
./signer log
# Substitute the verified public keys from the requesting device.
./signer sign nodekey:... tlpub:...
```

The wrapper also passes through add, remove and revoke-keys. Replace the
`tailscale lock` prefix in the official CLI instructions with `./signer`.
Keep secrets out of arguments, shell history and terminal recordings. Use
this wrapper only for public-key operations. Docker logging is disabled.
If interrupted, check `docker ps` and use `docker stop tailnet-lock-signer`
if necessary. A fixed container name blocks simultaneous sessions.

If status fails, check connectivity, node expiry, the Docker volume and TPM
access before retrying enrollment. Never prune the volume or clear the TPM
as a troubleshooting step. Losing either may require replacing this signer
using another trusted node. [Secure node state storage](https://tailscale.com/docs/features/secure-node-state-storage)
protects the state file at rest. It does not protect against a compromised
host, Docker administrator or running process. Never share this volume with Caddy.

Run `./tests/test-offline` to test startup failures with a dummy device, temporary
storage and networking disabled. Docker may pull the pinned image first.

## Maintenance and recovery

**The TPM alone cannot recover a deleted signer volume.** Review
[what to preserve](docs/RECOVERY.md#what-to-preserve-and-protect) and
[which failures prevent signing](docs/RECOVERY.md#can-i-still-sign) before
pruning volumes, moving disks or updating firmware.

If a volume or backup was copied, see [the theft scenarios and incident
responses](docs/RECOVERY.md#if-someone-steals-the-volume). The TUI's
[human approval step](docs/RECOVERY.md#human-approval-before-signing) helps
catch mistakes. Anyone who controls the signer host may bypass it.
The [roadmap](ROADMAP.md) describes planned independent approval for
each signature.

For a regular Docker signer, use **Encrypted backup** and **Restore backup**
under **Local → Backup & recovery** or follow the [Docker backup and restore steps](docs/DOCKER.md#backup-restore-and-replacement).
Test restoration offline on the original TPM. Keep another trusted signer
on separate hardware in case the TPM fails. These commands do not back up
offline Bunker keys or relay state.

Direct `./signer` maintenance uses Python 3.10+ and the standard library. Install age 1.3+
for backups and restores. Routine signing only needs the shell script and Docker.

| Command | Effect |
| --- | --- |
| `./signer doctor` | Open a copy of state with the TPM in a network-disabled container |
| `./signer identity` | Print a public JSON inventory record from online status |
| `./signer preflight` | Check the local TPM, online signing status and another listed signer |
| `./signer backup` | Archive state and history with age encryption |
| `./signer restore` | Populate a fresh volume and run offline diagnostics |
| `./signer recover` | Archive the old volume and enroll a replacement with explicit consent |

Use `--help` after a maintenance command for its arguments. The scripts assume a
local Docker daemon and exclusive use of their named volumes. Never give
untrusted users Docker access. This is an independent project. Review and test
it on disposable infrastructure before relying on it for recovery.

## Local checks

Run `shellcheck signer tests/test-offline`, `./tests/test-offline` and
`python3 -B -m unittest discover -s tests -v`. Python tests use disposable age keys and mock
Docker. Never commit state directories, USB transfers, backups or credentials.

## Optional offline signing prototype

[Bunker mode](docs/BUNKER.md) carries a node approval request and native signature
between machines over USB. It has a separate key and an experimental online
relay. Live relay submission remains unverified. Keep this on a test tailnet.
