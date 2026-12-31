# Signer operations and recovery

## Can I still sign?

**The TPM alone cannot recover your signing key.** The regular signer's
Tailnet Lock private key lives in the encrypted state in `tailscaled.state`.
The file also contains the data the original TPM needs to unlock it.
Deleting the disposable container is routine. Deleting the only copy of the
volume destroys your ability to sign with that identity.

For the same signer, you need **both** the original TPM with its storage
keys intact **and** one usable copy of that signer's state. To sign online,
the node must also be connected, authorized and trusted for signing. Check
the recorded `tlpub:` after recovery. A matching hostname or successful
login alone proves nothing about signing authority.

| What happened? | Can I sign with the original key? | Next step |
| --- | --- | --- |
| Container removed or host rebooted | Yes, if state and TPM are intact and the node remains authorized | Reuse the same volume and TPM |
| Login expired or status says `NeedsLogin` | Possibly. Login status alone cannot establish key loss | Preserve the state, authenticate on that volume and verify the key and trust |
| Volume lost, original TPM intact, usable backup available | Yes, after a successful restore and trust check | [Restore to a fresh volume](#firmware-update-or-storage-failure) |
| Volume lost and no usable backup, even with the original TPM | No | Have another trusted signer authorize a replacement |
| TPM cleared, permanently lost or replaced, even with a backup | No | [Replace the signer](#tpm-cleared-or-replaced) |
| Lost the private age identity but the live signer still works | Yes, but archives encrypted only to that identity are inaccessible | Create a new backup with a new recipient and test it |
| Key intact but removed from the trusted set | No longer authorized | Check why it was removed before considering any trust change |

If a device or volume suddenly appears missing, check the Docker context,
`SIGNER_VOLUME`, mounts and TPM permissions first. **Do not enroll into
an empty volume to test recovery.** Docker can create a new volume with
the old name. Stop writes and preserve any recoverable storage first.

## If someone steals the volume

**A copy of the regular signer volume alone should not let someone sign
or impersonate the node on another machine.** This assumes the private
keys were stored only in TPM-encrypted state and the attacker cannot use
the original TPM or access a running signer. If you cannot establish
those facts, treat the signing key as potentially compromised.

| What the attacker has | Expected exposure | What to do |
| --- | --- | --- |
| Stock image or launcher alone | No signer identity is bundled. | Check whether any state, backups or credentials were taken separately. |
| A copy of `tailnet-lock-state` | The sealed private keys should remain inaccessible. Files outside `tailscaled.state`, including lock history, may reveal public keys and trust changes. | Determine how the copy was obtained. Check for host or Docker access during the incident. |
| The original TPM alone | The TPM cannot reconstruct missing state. | Secure remaining copies and assess whether the attacker could also obtain one. |
| An encrypted `.tar.age` backup alone | The archive contents should remain private. The filename, size and timestamps may be visible. | Check that the corresponding private age identity was stored separately. |
| Backup and matching private age identity | The attacker can read the archived volume. The inner TPM seal still protects the signer state. | Replace the backup recipient and make a fresh backup. Treat older archives as exposed. |
| Usable state and access to the original TPM, including a stolen host with accessible storage | The attacker may be able to use the signer without knowing an operator password. | Treat the signing key as potentially compromised. |
| Root or Docker control on the signer host, or permission to run arbitrary workloads with the signer volume and TPM | The attacker may operate the signer or obtain keys while they are in memory, even if the container was initially stopped. | Isolate the host and start revocation from independent trusted hardware. |
| The plaintext Tailnet Lock private key | The attacker can produce signatures under that key without the volume or TPM. Trust in that key determines whether those signatures are accepted. | Start revocation immediately and review changes made during the exposure. |

**A copy and write access have different consequences.** Someone who can
modify storage may delete state or substitute an older copy. Keep a dated,
off-host backup and an independent record of the expected signer. A passing
recovery drill does not prove that the archive is current.

For suspected signing-key exposure, follow Tailscale's
[compromised signer revocation procedure](https://tailscale.com/docs/features/tailnet-lock#revoke-a-compromised-signing-node).
Routine removal, deleting the container or changing the login does not
resolve a copied signing key. Revocation can require multiple independent
trusted signers. Check [emergency options](#if-a-signer-is-lost) if too
few remain.

These expectations apply to the regular signer. The [Bunker relay](BUNKER.md)
stores ordinary node credentials separately. Treat a stolen relay volume
as possible node impersonation and retire the affected relay. A relay
configured without signing authority cannot issue new trusted signatures.

## Human approval before signing

1. Obtain the intended device's full node key and rotation key through
   a trusted channel independent of the request. A hostname alone is
   insufficient.
2. Compare both keys with the TUI review screen. For a relay submission,
   also verify the signer pin against your independent inventory.
3. Cancel on any mismatch. Type `SIGN` or `SUBMIT` only for the operation
   you reviewed.

The TUI asks for confirmation to prevent operator mistakes. The regular
`./signer sign` and `./container sign` commands do not require that TUI
step. The TPM protects stored state and does not require a person to
approve each signature. Neither a typed confirmation nor hardware
attestation establishes human presence on a compromised host.

If you need approval that survives a host compromise, the signing key
must remain outside that host's control. A separate trusted device would
need to display the exact operation and keys and enforce approval for
that request. Tailnet Lock Bunker does not currently enforce this for the regular
signer. Do not grant signing authority to a host you cannot trust.

## What to preserve and protect

| Item | What to keep and why |
| --- | --- |
| Regular signer | Preserve the entire selected Docker volume (default `tailnet-lock-state`), including lock history. Record the physical TPM and host it belongs to. Protect access to the running host and Docker daemon because they can operate the signer. |
| Backup and decryption key | Keep a verified, recent `.tar.age` archive off-host. Store the matching private age identity separately. The public `age1...` recipient can encrypt backups but cannot restore them. The Docker backup command covers only the selected regular signer volume. |
| Independent signer | Keep another working, trusted signer on a different machine and TPM. A second volume on the same machine shares the same hardware failure risk. |
| Emergency access | Keep Tailnet Lock disablement secrets and admin account recovery access somewhere reachable without the tailnet. Protect each secret like a password. Record whether you opted into Tailscale support escrow. |
| Public inventory | Keep the full `tlpub:`, volume name, host, and date independently of the signer. The public key identifies the signer but cannot sign or unlock state. |
| Offline Bunker | Preserve `tailnet-lock-bunker-keys` or the standalone key directory containing `bunker.state`, plus its original TPM. Protect the integrity of the independently recorded public pin. Live relay submission remains experimental. |
| Online relay | Protect `tailnet-lock-relay` as an ordinary node credential. Losing it can require new relay enrollment and authorization. It contains no backup of the offline signing key. |

## If a signer is lost

1. **Another trusted signer works.** Use it to authorize a replacement.
   Losing one key does not require disabling Tailnet Lock. If theft or
   compromise is possible, follow the upstream revocation procedure.
2. **No trusted signer can be recovered, but a disablement secret survives.**
   One valid secret is sufficient to disable Tailnet Lock. If you opted
   into support escrow, contact Tailscale support. Disabling removes the
   protection and does not recover any key. Verify devices before setting
   up fresh signers and saving new secrets.
3. **No recoverable trusted signer, no usable disablement secret and no
   support escrow.** You cannot centrally recover the existing lock or
   sign new nodes with the lost keys. Admin login alone cannot fix this.
   Tailscale documents a last-resort local override on each accessible
   node. It neither restores signing authority nor repairs the tailnet
   centrally. Plan for devices you cannot reach independently.

See [Tailscale's Tailnet Lock recovery guidance](https://tailscale.com/docs/features/tailnet-lock)
and [secure node state storage](https://tailscale.com/docs/features/secure-node-state-storage).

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
instead of routine removal. If no trusted signer survives, see
[the emergency options](#if-a-signer-is-lost).
