# Docker and TPM passthrough

Use a trusted Linux host, a **local** Docker Engine, a POSIX shell and standard
Linux utilities. Go, Python, age and Tailscale run inside containers.
Run the commands from this repository. The shell launches one container per
operation and handles local file redirection. No container needs a Docker
socket, privileged mode, host networking, a TUN device or published ports.

## Build and check

```sh
docker context show
ls -l /dev/tpmrm0
./container build
./test-container
./test-offline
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

Follow [first use](README.md#first-use) to authorize this device. Preflight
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
