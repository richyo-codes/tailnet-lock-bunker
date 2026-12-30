"""Network-isolated maintenance tasks. The host shell selects the mounts."""
import json
import os
import subprocess
import sys

from maintenance import DOCTOR_SCRIPT, identity, run, validate


def main(action, *args):
    os.umask(0o077)
    if action in ("identity", "preflight"):
        report = identity(json.load(sys.stdin), args[0], action == "preflight")
        print(json.dumps(report, indent=2))
        return
    os.chdir("/state")
    if action == "restore":
        if os.listdir("."):
            sys.exit("Refusing nonempty restore destination")
        raw = run("age", "-d", "-i", "/recovery.key", data=sys.stdin.buffer.read())
        run("tar", "xf", "-", data=validate(raw))
    elif action in ("backup", "doctor"):
        raw = run("tar", "cf", "-", ".")
        validate(raw)
        if action == "backup":
            sys.stdout.buffer.write(run("age", "-r", args[0], data=raw))
        else:
            run("/bin/sh", "-eu", "-c", DOCTOR_SCRIPT)
            print("Offline daemon accepted a copy of the sealed state.")
    else:
        sys.exit("Use ./container on the host")


if __name__ == "__main__":
    try:
        main(*sys.argv[1:])
    except (OSError, ValueError, subprocess.CalledProcessError) as exc:
        sys.exit(f"Maintenance failed: {exc}")
