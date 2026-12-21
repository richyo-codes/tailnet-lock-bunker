# Signer operations and recovery

## Prepare before maintenance

Use independent signers on separate machines with separate TPMs. Three gives
you room to lose one while another is down. Keep a current public inventory
outside their volumes. Record the host, Docker context, selected volume, date
and full tlpub key. Keep it private because it describes your infrastructure.

```sh
umask 077
docker context show
./signer identity > ~/signer-public.json
./signer preflight
```

Run preflight separately on a surviving signer. Compare the expected keys.
Preflight can see another listed key even if that device is broken. Confirm
that a second operator or device can actually sign. Locate the disablement
secrets generated at initialization in separate secure storage. If these
checks fail, postpone any planned TPM clear.

## Back up

Generate a dedicated age identity on a trusted recovery machine once. Store
the private file separately from backups and the signer. Copy only the
recipient string to the signer and verify it independently.

```sh
age-keygen -o recovery.key
age-keygen -y recovery.key
```

On the signer, replace the example recipient and use a fresh destination.

```sh
recipient='age1...'
./signer backup ~/before-update.tar.age --recipient "$recipient"
```

Copy the archive off-host. The archive contains the entire state volume,
including history. The outer age layer protects metadata. The inner
[TPM seal](https://tailscale.com/docs/features/secure-node-state-storage)
still requires the original TPM and its original storage keys. An age key
alone cannot restore a wiped TPM. Keep archives in trusted storage, record
their origin and date, and protect against substitution and rollback.
Only restore your own most recent known-good archive.

## Firmware update or storage failure

1. Complete the checks and backup above. Stop any running session.
2. Follow vendor guidance. Avoid clearing or switching TPMs.
3. Run `./signer doctor` and `./signer preflight` after reboot. Compare identity.
4. On failure, check the Docker context, volume name, TPM selection,
   permissions and device availability first. Never delete state to retry.

For lost storage or a restore drill on the same intact TPM, make the age
identity available securely and specify a new volume. Run this on a trusted
host. The decrypted archive is handled in memory. Only the state file is
TPM-sealed. The helper checks archive paths and rejects links and plaintext
state. It preserves regular files and recreates directories as needed.

```sh
./signer restore ~/before-update.tar.age --identity /secure/recovery.key \
  --new-volume tailnet-lock-state-restored
```

A successful offline check ends a drill. Do not bring a second copy online.
For an actual restoration, select the restored volume and compare public
identity against inventory before resuming operations.

```sh
export SIGNER_VOLUME=tailnet-lock-state-restored
./signer identity
./signer preflight
```

Retain the volume choice in your operator configuration for future sessions.
The default remains `tailnet-lock-state`. A failed restore may leave a partial
new volume. Investigate before retrying with another fresh name.

## TPM cleared or replaced

A confirmed TPM reset requires a new signing identity. Confirm that a
surviving signer works first. If the old sealed file remains readable as
bytes, archive it and initiate enrollment on the replacement TPM.

```sh
./signer recover ~/retired.tar.age --recipient "$recipient" \
  --new-volume tailnet-lock-state-replacement --enroll
export SIGNER_VOLUME=tailnet-lock-state-replacement
```

Recovery stops if archival fails. If the original volume is missing or
corrupted, preserve any remaining evidence separately. After confirming the
loss, explicitly choose a fresh volume with the export above and use
`./signer enroll`. Enrollment can time out pending approval. Keep using the
same replacement volume. Never reinitialize Tailnet Lock for this procedure.

On a surviving trusted signer, verify both replacement public keys from an
independent channel and follow the admin console's node signing instructions.
Grant signing authority separately. Use the **replacement** tlpub key here.

```sh
./signer sign nodekey:... tlpub:...
./signer add tlpub:...
```

Verify the replacement with preflight. On the surviving signer, remove the
**retired** tlpub key from inventory using `./signer remove tlpub:...`.
Keep default re-signing enabled. Verify the trusted key list and retire the
obsolete device in the admin console. Preserve archives until verified.

For suspected compromise, follow the [Tailnet Lock revocation procedure](https://tailscale.com/docs/features/tailnet-lock)
instead of routine removal. If all trusted signers are lost, use a saved
disablement secret via the admin console or contact Tailscale support if
you escrowed one with them. Disabling removes Tailnet Lock protection.
Verify devices before initializing again and saving new secrets. Without
an available recovery path, centralized recovery may be impossible.
