# Tailnet Lock Bunker roadmap

## Independent human approval for each signature

**Planned · Design and feasibility**
An operator should be able to review and authorize one specific Tailnet
Lock signature even if the machine requesting it is compromised.
[Current confirmation prompts](docs/RECOVERY.md#human-approval-before-signing)
help prevent mistakes. A host administrator can bypass them.

### 1. Choose where approval is enforced

- [ ] Evaluate a hardware security key and a separate trusted signing
      device. Document what the operator can verify on each device and
      where the signing key becomes usable.
- [ ] Require a trusted display of the operation, tailnet, signer identity,
      target node key and rotation key. A touch alone cannot tell the
      operator which request they are approving.
- [ ] Check whether the stock signer can enforce this across Docker
      and direct CLI access. If the requesting host can still
      sign independently, keep that deployment outside the protected mode.

### 2. Prototype on a disposable tailnet

- [ ] Start with one device signature. Keep the signing key under the
      approving device's control. Verify that the tailnet accepts the
      result through the intended submission path.
- [ ] Bind approval to the exact reviewed request. Reject changed keys,
      reused approvals, cancellation, timeouts and interrupted sessions.
      Document whether an already issued signature can be resubmitted.
- [ ] Account for trust changes such as adding another signer. Document
      which operations require separate approval and block unprotected
      paths to equivalent authority.

### 3. Verify failure and recovery behavior

- [ ] Test that a requester with Docker administration access
      cannot obtain a new signature without independent approval.
- [ ] Simulate a lost approval device. Use a surviving independent signer
      to authorize a replacement and retire the old key. Verify that
      recovery never silently falls back to unattended signing.
- [ ] Publish tested hardware, supported workflows, remaining risks and
      recovery steps before recommending this mode for production.
