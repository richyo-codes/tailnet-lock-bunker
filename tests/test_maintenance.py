import io
import json
import tarfile
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from scripts import maintenance as m


def archive(name="tailscaled.state", state=None):
    if state is None:
        state = {"key": {"Private": "AQ==", "Public": "Ag=="}, "data": "Aw==", "nonce": "BA=="}
    data = json.dumps(state).encode()
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w") as out:
        entry = tarfile.TarInfo(name)
        entry.size = len(data)
        out.addfile(entry, io.BytesIO(data))
    return buf.getvalue()


class Maintenance(unittest.TestCase):
    def test_reject(self):
        for data in (archive("../tailscaled.state"), archive("/tailscaled.state"),
                     archive(state={"_machinekey": "test"}), archive("other")):
            with self.assertRaises(ValueError):
                m.validate(data)

    def test_reject_unsafe_entries_alongside_valid_state(self):
        for name, kind in (("./tailscaled.state", tarfile.REGTYPE),
                           ("link", tarfile.SYMTYPE),
                           ("hardlink", tarfile.LNKTYPE),
                           ("pipe", tarfile.FIFOTYPE)):
            with self.subTest(name=name):
                buf = io.BytesIO(archive())
                with tarfile.open(fileobj=buf, mode="a") as out:
                    entry = tarfile.TarInfo(name)
                    entry.type = kind
                    if entry.islnk() or entry.issym():
                        entry.linkname = "tailscaled.state"
                    out.addfile(entry)
                with self.assertRaisesRegex(ValueError, "Invalid or duplicate archive entry"):
                    m.validate(buf.getvalue())

    def test_preflight(self):
        public = "tlpub:" + "a" * 64
        st = dict(Enabled=True, PublicKey=public, NodeKeySigned=True,
                  TrustedKeys=[dict(Public=public, Votes=1), dict(Public="tlpub:"+"b"*64, Votes=1)])
        self.assertTrue(m.identity(st, "test", True)["trusted"])
        st["TrustedKeys"][1]["Meta"] = {"purpose":"pre-auth key"}
        with self.assertRaises(ValueError):
            m.identity(st, "test", True)

    @patch("scripts.maintenance.container")
    def test_backup(self, docker):
        docker.return_value = archive()
        with tempfile.TemporaryDirectory() as tmp:
            key = Path(tmp)/"key"
            out = Path(tmp)/"backup.age"
            m.run("age-keygen", "-o", key)
            recipient = m.run("age-keygen", "-y", key).decode().strip()
            m.backup("image","test",out,recipient)
            with self.assertRaises(FileExistsError):
                m.backup("image","test",out,recipient)
            self.assertEqual(m.run("age","-d","-i",key,"--",out), archive())

    @patch("scripts.maintenance.run", return_value=b"tailnet-lock-state-existing\n")
    def test_refuse_existing(self, run):
        with self.assertRaises(ValueError):
            m.main("image","old",["restore","file","--identity","key","--new-volume","tailnet-lock-state-existing"])
        run.assert_called_once_with("docker","volume","ls","-q")

    @patch("scripts.maintenance.run", return_value=b"")
    @patch("scripts.maintenance.subprocess.run")
    @patch("scripts.maintenance.backup", side_effect=ValueError("failed"))
    def test_recovery_requires_backup(self, backup, launch, volumes):
        with self.assertRaises(ValueError):
            m.main("image","old",["recover","file","--recipient","recipient","--new-volume","tailnet-lock-state-new","--enroll"])
        launch.assert_not_called()

    @patch("scripts.maintenance.doctor")
    @patch("scripts.maintenance.container")
    @patch("scripts.maintenance.run", side_effect=[b"old\n", archive()])
    def test_restore_targets_fresh_volume(self, run, docker, doctor):
        target = "tailnet-lock-state-new"
        m.main("image","old",["restore","file","--identity","key","--new-volume",target])
        self.assertEqual(docker.call_args.args[1],target)
        m.validate(docker.call_args.kwargs["data"])
        doctor.assert_called_once_with("image",target)

    @patch("scripts.maintenance.run", return_value=b"old\n")
    @patch("scripts.maintenance.subprocess.run")
    @patch("scripts.maintenance.backup")
    @patch.dict("os.environ", clear=True)
    def test_recovery_target(self, backup, launch, volumes):
        target = "tailnet-lock-state-new"
        m.main("image","old",["recover","file","--recipient","recipient","--new-volume",target,"--enroll"])
        backup.assert_called_once_with("image","old",Path("file"),"recipient")
        launch.assert_called_once_with([m.SIGNER,"enroll"],check=True)
        self.assertEqual(m.os.environ["SIGNER_VOLUME"],target)
