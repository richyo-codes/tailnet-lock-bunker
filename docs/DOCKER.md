# Docker and TPM passthrough

Use a trusted Linux host, a **local** Docker Engine, a POSIX shell and standard
Linux utilities. Go, Python, age and Tailscale run inside containers.
Run the commands from this repository. The shell launches one container per
operation and handles local file redirection. No container needs a Docker
socket, privileged mode, host networking, a TUN device or published ports.

## Where Tailscale runs

**Leave Tailscale off the Docker host.** Run `./container`, `./signer` or the
TUI on the host. The commands below describe what runs inside the containers.
They are not host setup instructions. A bare `tailscale` command on the host
would normally target a different daemon and identity.

The regular signer uses two executables from the pinned Tailscale image.
`tailscaled` opens the TPM-sealed state, connects to the tailnet and performs
Tailnet Lock operations. The `tailscale` CLI sends it requests over a Unix
socket inside the container. The launcher stops the daemon on exit. The
next invocation reuses the identity in the same Docker volume.

### Docker command map

The [signer launcher](../signer) starts the daemon with
`tailscaled --tun=userspace-networking --statedir=/var/lib/tailscale --encrypt-state=true --no-logs-no-support`.
It waits for the socket, runs any enrollment step, then calls
`tailscale wait --timeout=60s` before each lock command. The lock command
has a separate 120-second limit.

| Action | Commands inside the container |
| --- | --- |
| Enroll | `tailscale up --hostname=NAME --accept-dns=false --shields-up` with a 300-second limit, then wait and `tailscale lock status` |
| Status, pending nodes, visible peers and trusted signers in the TUI | `tailscale lock status --json=1` supplies all four views |
| Identity and preflight | `tailscale lock status --json=1` followed by offline parsing. Preflight also runs doctor first |
| Regular lock operations | `tailscale lock` followed by the requested subcommand and arguments. The launcher accepts `status`, `log`, `sign`, `add`, `remove`, `init` and `revoke-keys` |
| Doctor and post-restore check | With networking disabled, start `tailscaled` on a temporary copy under `/tmp/check` and poll `tailscale status --json`. This checks daemon startup, not online authorization |
| Replacement recovery | Back up the original volume, then run the enrollment sequence on a fresh volume |

**Renaming, reauthentication and replacement are separate operations.**
The launchers accept `SIGNER_HOSTNAME` for enrollment. They do not provide
a dedicated `tailscale set --hostname=NAME` action or pass `--force-reauth`
to `tailscale up`. Running enrollment again may reuse an existing login.
Avoid `recover` for a name change. It creates a separate identity.

### Operations that use neither executable

* Backup key generation, backup and archive extraction use local tools.
  The subsequent restore check runs doctor as described above.
* Bunker key initialization, public key display, request creation, signing
  and verification use Go libraries directly.
* Bunker relay and submit use Go's embedded `tsnet` client. These operations
  **do go online** with a separate relay identity in `tailnet-lock-relay`.
  The Docker Bunker image contains neither Tailscale executable.

## Use release images

On a connected Linux machine, verify the console archive against the
release checksums and extract it. In the extracted `tailbunker` directory run

```sh
docker context show
./container pull
./tailbunker
```

The release workflow publishes two multi-architecture images to GitHub
Container Registry for each validated `vMAJOR.MINOR.PATCH` tag. Both support
Linux AMD64 and ARM64.

| Image | Purpose |
| --- | --- |
| `ghcr.io/richyo-codes/tailnet-lock-bunker/tools` | Maintenance, diagnostics and encrypted backups |
| `ghcr.io/richyo-codes/tailnet-lock-bunker/bunker` | Experimental Go signing and relay commands |

The launcher pulls both images by the SHA-256 digests in the bundle's
`IMAGES.txt`. It also pulls the pinned official Tailscale image for regular
signing. After all downloads succeed, it tags the two project images locally
with the same names as a source build. The Docker context shares those tags,
so rerun `./container pull` when changing releases. Keep the verified launcher
and image list together. For a disconnected signer, follow the
[offline transfer steps](#experimental-usb-bunker-mode) instead.

Maintainers should check both packages' visibility after the first release.
[GitHub defaults new packages to private](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry#pushing-container-images).
Anonymous pulls require public package visibility. If a package requires
authentication, sign in to GHCR or build locally.

## Build and check

```sh
docker context show
ls -l /dev/tpmrm0
./container build
./tests/test-container
./tests/test-offline
```

Build on a connected machine of the target architecture. The launcher pulls
the pinned official Tailscale image for normal signing and builds two local
Dockerfile targets. The tools image handles maintenance. The Bunker image
contains a static executable and CA certificates. The tests use generated
fixtures and dummy devices. They work without a physical TPM and do not
prove that your TPM is accessible.

| Operation | Network | TPM | Persistent volume |
| --- | --- | --- | --- |
| Enroll, status and lock commands | Online | Yes | `tailnet-lock-state` |
| Doctor | Disabled | Yes | Read-only signer state copied to tmpfs |
| Identity and preflight | Online status, offline parsing | Yes | Signer state |
| Key generation and archive processing | Disabled | No | Backup reads source, restore writes a fresh volume |
| Bunker init, public and sign | Disabled | Yes | `tailnet-lock-bunker-keys` |
| Bunker request and verify | Disabled | No | None |
| Bunker relay and submit | Online | No | `tailnet-lock-relay` |

TPM operations pass `--device /dev/tpmrm0:/dev/tpmrm0:rw` and drop Linux
capabilities. This gives the process access to the host TPM. Use trusted
images. If the device is missing, check firmware settings, the host driver,
device permissions and local container security policy. Rootless Docker may
lack access. Avoid weakening host isolation to get around device errors.
The TPM protects stored keys. Running processes can access unsealed keys.

## Regular signer

```sh
# Optional device name, also used during recovery enrollment
export SIGNER_HOSTNAME=example-signer
./container enroll
./container doctor
./container status
./container identity
./container preflight
# Substitute independently verified public keys
./container sign nodekey:... tlpub:...
```

Follow [first use](../README.md#first-use) to authorize this device. Preflight
expects a signed, trusted node and another listed signing key. Confirm the
other signer works independently. All regular lock operations accept the
same arguments as `./signer`. Existing installations reuse the same volume.
Never point two nodes at one volume. Docker volume pruning can destroy keys.

## Backup, restore and replacement

Follow [the recovery runbook](RECOVERY.md) with `./container` in place of
`./signer`. Create the age identity once on a separate trusted recovery host
with the tools image. Save the private file securely. Record the public
recipient printed on stderr.

```sh
./container keygen /secure/recovery.key
```

On the signer, substitute that public recipient. Choose a fresh file.
A failed operation can leave an empty output file. Check exit status.

```sh
./container backup ~/signer.tar.age --recipient age1...
```

To restore on the same intact TPM, provide the archive and a trusted local
copy of the private age identity. Restore checks the new volume offline
after decryption. For a drill, leave the original selected.

```sh
./container restore ~/signer.tar.age --identity /secure/recovery.key \
  --new-volume tailnet-lock-state-restored
```

After a confirmed TPM clear, an archive cannot reopen the sealed key.
Verify a surviving signer first. To archive the retired state and enroll
a replacement, explicitly request enrollment.

```sh
./container recover ~/retired.tar.age --recipient age1... \
  --new-volume tailnet-lock-state-replacement --enroll
export SIGNER_VOLUME=tailnet-lock-state-replacement
```

Complete approval and trust replacement using the recovery runbook.
The export lasts for the current shell. Retain the selected volume name.

## Experimental USB Bunker Mode

Read [Bunker Mode](BUNKER.md) for the trust model and limitations. Use a
disposable test tailnet. Live control-plane relay acceptance is unverified.

On the build host, export the Bunker image. Transfer the launcher and image
to the offline host using trusted media. Verify both against independently
obtained checksums before use. Keep the offline host physically disconnected.

```sh
docker save -o bunker-image.tar tailnet-lock-bunker:local
sha256sum container bunker-image.tar
```

On the offline host, run the launcher from a trusted local directory.

```sh
docker load -i bunker-image.tar
./container bunker init
./container bunker public
```

Record the public signer pin independently. Authorize it from an existing
trusted test signer. The offline key stays in its own TPM-sealed Docker
volume. Regular signer backups exclude this volume. Prepare independent
signers before relying on any device. The online relay uses ordinary file
state, so protect its host storage.

On the online host, enroll the relay as a regular node without signing
authority. Create a request from verified target keys.

```sh
# Keep this optional name set for subsequent submissions
export RELAY_HOSTNAME=example-relay
./container bunker relay
./container bunker request nodekey:... tlpub:... > request.transfer
```

Copy only the request to the offline host. Check both keys independently
before typing SIGN. Copy the resulting response back to the online host.

```sh
./container bunker sign request.transfer > response.transfer
```

On the online host, substitute the previously recorded signer pin. Verify
the target keys again before typing SUBMIT. Confirm the target's actual
authorization separately with `tailscale lock status`.

```sh
pin='tlpub:...'
./container bunker verify response.transfer "$pin"
./container bunker submit response.transfer "$pin"
```

Use fresh local output filenames and check the exit status before copying.
The launcher stages a single input file or age identity in a private
directory under /dev/shm and mounts the copy read-only with a private SELinux
label. It removes that copy on normal exit. Check for leftover lock-input
directories after an abrupt interruption. Never mount the entire USB drive
into the container or run a launcher from untrusted media.
