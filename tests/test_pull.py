"""Exercise the release launcher without accessing Docker or a registry."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
TOOLS = "ghcr.io/example/tailbunker/tools@sha256:" + "a" * 64
BUNKER = "ghcr.io/example/tailbunker/bunker@sha256:" + "b" * 64


class Pull(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.launcher = shutil.copy(ROOT / "container", self.root)
        self.log = self.root / "commands"
        self.log.touch()
        docker = self.root / "docker"
        docker.write_text('#!/bin/sh\necho "$*" >> "$LOG"\n[ "$2" != "$FAIL" ]\n')
        docker.chmod(0o700)

    def invoke(self, pins, fail="", args=()):
        if pins is not None:
            (self.root / "IMAGES.txt").write_text(pins)
        return subprocess.run([self.launcher, "pull", *args], capture_output=True,
                              env=dict(os.environ, PATH=f"{self.root}:/usr/bin:/bin",
                                       LOG=str(self.log), FAIL=fail)).returncode

    def test_install(self):
        self.assertEqual(self.invoke(f"{TOOLS}\n{BUNKER}\n"), 0)
        calls = self.log.read_text().splitlines()
        self.assertRegex(calls[0], r"^pull tailscale/tailscale:v[0-9.]+@sha256:[a-f0-9]{64}$")
        self.assertEqual(calls[1:], [
            f"pull {TOOLS}", f"pull {BUNKER}",
            f"tag {TOOLS} tailnet-lock-tools:local",
            f"tag {BUNKER} tailnet-lock-bunker:local",
        ])

    def test_package_uses_explicit_pins(self):
        pins = self.root / "downloaded pins.txt"
        pins.write_text(f"{TOOLS}\n{BUNKER}\n")
        self.assertEqual(self.invoke(None, args=[pins]), 0)
        self.assertIn(f"pull {BUNKER}", self.log.read_text())
        self.log.write_text("")
        pins.write_text("invalid\n")
        self.assertNotEqual(self.invoke(None, args=[pins]), 0)
        self.assertNotEqual(self.invoke(None, args=[pins, pins]), 0)
        self.assertEqual(self.log.read_text(), "")

    def test_reject_before_docker(self):
        for pins in (None, TOOLS + "\n", f"{BUNKER}\n{TOOLS}\n",
                     f"{TOOLS}\n{BUNKER}\nextra", f"{TOOLS}\n{BUNKER[:-1]}\n",
                     f"{TOOLS.split('@')[0]}:latest\n{BUNKER}\n",
                     f"{TOOLS}\n{BUNKER.replace('example', 'other')}\n"):
            with self.subTest(pins=pins):
                self.assertNotEqual(self.invoke(pins), 0)
                self.assertEqual(self.log.read_text(), "")

    def test_failed_download_preserves_local_tags(self):
        self.assertNotEqual(self.invoke(f"{TOOLS}\n{BUNKER}\n", fail=BUNKER), 0)
        self.assertNotIn("tag ", self.log.read_text())
