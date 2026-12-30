"""Host-side maintenance. Secrets stay out of command-line arguments."""
import argparse
import io
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tarfile

SIGNER = Path(__file__).resolve().parents[1] / "signer"
STATE = "tailscaled.state"


def run(*args, data=None):
    return subprocess.run(args, input=data, stdout=subprocess.PIPE, check=True).stdout


def require(condition, message):
    if not condition:
        raise ValueError(message)


def container(image, volume, script, *, data=None, tpm=False):
    # Share the live signer's name so maintenance cannot race a signing session.
    options = ["docker", "run", "--rm", "--name", "tailnet-lock-signer",
               "--network", "none", "--read-only", "--cap-drop", "ALL",
               "--security-opt", "no-new-privileges", "--log-driver", "none",
               "--ulimit", "core=0", "--tmpfs", "/run", "--tmpfs", "/tmp"]
    if tpm:
        options += ["--device", "/dev/tpmrm0:/dev/tpmrm0:rw"]
    mount = f"type=volume,src={volume},dst=/state"
    if data is None:
        mount += ",readonly"
    else:
        options.append("-i")
    return run(*options, "--mount", mount, "--entrypoint", "/bin/sh", image,
               "-eu", "-c", "umask 077; cd /state; " + script, data=data)


def snapshot(image, volume):
    raw = container(image, volume, "test -s tailscaled.state && tar cf - .")
    validate(raw)
    return raw


def validate(raw):
    # Repack regular files only. Never feed caller-supplied tar headers to Docker.
    clean = io.BytesIO()
    seen = set()
    with tarfile.open(fileobj=io.BytesIO(raw), mode="r:") as src, \
            tarfile.open(fileobj=clean, mode="w") as dst:
        for item in src:
            path = Path(item.name)
            require(not path.is_absolute() and ".." not in path.parts, "Unsafe path")
            if item.isdir():
                continue
            require(item.isfile() and not item.issparse() and path not in seen,
                    "Invalid or duplicate archive entry")
            seen.add(path)
            content = src.extractfile(item).read()
            if str(path) == STATE:
                state = json.loads(content)
                require(isinstance(state, dict) and set(state) == {"key", "nonce", "data"}
                        and isinstance(state["key"], dict)
                        and all(state["key"].get(k) for k in ("Private", "Public"))
                        and state["nonce"] and state["data"], "Expected TPM-sealed state")
            entry = tarfile.TarInfo(str(path))
            entry.size = len(content)
            entry.mode = 0o600
            dst.addfile(entry, io.BytesIO(content))
    require(Path(STATE) in seen, "Missing signer state")
    return clean.getvalue()


def backup(image, volume, archive, recipient):
    raw = snapshot(image, volume)
    ciphertext = run("age", "-r", recipient, data=raw)
    with archive.open("xb") as out:
        out.write(ciphertext)
    print(f"Saved {volume} to {archive}", file=sys.stderr)


DOCTOR_SCRIPT = """
        mkdir -p /run/tailscale /tmp/check
        cp tailscaled.state /tmp/check/
        tailscaled --tun=userspace-networking --statedir=/tmp/check \
            --encrypt-state=true --no-logs-no-support &
        pid=$!
        trap 'kill "$pid" 2>/dev/null || true; wait "$pid" || true' EXIT
        for i in $(seq 1 100); do
            kill -0 "$pid" || exit 1
            if [ -S /run/tailscale/tailscaled.sock ] &&
                timeout 3 tailscale status --json >/dev/null 2>&1; then exit 0; fi
            sleep 0.1
        done
        exit 1
    """


def doctor(image, volume):
    # Exercise daemon startup on a throwaway copy. No sign-in or network access.
    snapshot(image, volume)
    container(image, volume, DOCTOR_SCRIPT, tpm=True)
    print(f"{volume}: offline daemon accepted the state copy", file=sys.stderr)


def identity(status, volume, check):
    public = status.get("PublicKey", "")
    require(re.fullmatch(r"tlpub:[0-9a-f]{64}", public), "Missing Tailnet Lock key")
    trusted = {k["Public"] for k in status.get("TrustedKeys", [])
               if k.get("Votes", 0) > 0 and (k.get("Meta") or {}).get("purpose") != "pre-auth key"}
    if check:
        require(status.get("Enabled") and status.get("NodeKeySigned") and public in trusted,
                "This node is not a signed, trusted signer")
        require(len(trusted) >= 2, "No other trusted signer listed")
    return dict(volume=volume, public_key=public, node_key=status.get("NodeKey"),
                trusted=public in trusted, other_signers=sorted(trusted - {public}))


def main(image, volume, args):
    os.umask(0o077)
    parser = argparse.ArgumentParser(prog="./signer")
    actions = parser.add_subparsers(dest="action", required=True)
    for name in ("doctor", "identity", "preflight"):
        actions.add_parser(name)
    for name in ("backup", "recover", "restore"):
        sub = actions.add_parser(name)
        sub.add_argument("archive", type=Path)
        if name == "restore":
            sub.add_argument("--identity", required=True, type=Path)
        else:
            sub.add_argument("--recipient", required=True)
        if name != "backup":
            sub.add_argument("--new-volume", required=True)
        if name == "recover":
            sub.add_argument("--enroll", required=True, action="store_true")
    opts = parser.parse_args(args)
    if opts.action in ("doctor", "preflight"):
        doctor(image, volume)
        if opts.action == "doctor":
            return
    if opts.action in ("identity", "preflight"):
        check = opts.action == "preflight"
        report = identity(json.loads(run(SIGNER, "status", "--json=1")), volume, check)
        print(json.dumps(report, indent=2))
        if check:
            print("Verify another signer independently and locate disablement secrets.",
                  file=sys.stderr)
        return
    if opts.action == "backup":
        return backup(image, volume, opts.archive, opts.recipient)
    target = opts.new_volume
    require(re.fullmatch(r"tailnet-lock-state-[A-Za-z0-9_.-]+", target)
            and target != volume, "Use a fresh tailnet-lock-state-NAME volume")
    existing = run("docker", "volume", "ls", "-q").decode().splitlines()
    require(target not in existing, "Target volume already exists")
    if opts.action == "restore":
        raw = run("age", "-d", "-i", opts.identity, "--", opts.archive)
        container(image, target, 'test -z "$(ls -A)" && tar xf -', data=validate(raw))
        doctor(image, target)
    else:
        backup(image, volume, opts.archive, opts.recipient)
        print(f"Enrolling in {target}. Keep this name even if login times out.", flush=True)
        os.environ["SIGNER_VOLUME"] = target
        subprocess.run([SIGNER, "enroll"], check=True)
    print(f"Original retained. To select the new volume: export SIGNER_VOLUME={target}")


if __name__ == "__main__":
    try:
        main(sys.argv[1], sys.argv[2], sys.argv[3:])
    except (OSError, ValueError, tarfile.TarError, subprocess.CalledProcessError) as exc:
        sys.exit(f"Maintenance failed: {exc}")
