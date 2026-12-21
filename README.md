# On-demand Tailnet Lock signer

Run one Tailnet Lock command per disposable container. The official Tailscale
image is pinned by digest. The launcher starts tailscaled directly with mandatory
TPM encryption, userspace networking and no published ports. Docker removes the
container when the command exits. The named volume `tailnet-lock-state` persists
the identity and Tailnet Lock history. No background service or restart policy
is installed.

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

Run `./test-offline` to test startup failures with a dummy device, temporary
storage and networking disabled. Docker may pull the pinned image first.
