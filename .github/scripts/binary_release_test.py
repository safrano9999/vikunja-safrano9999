"""Checks for the release-to-image trust boundary; run on GitHub runners."""
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import struct
import tarfile
import tempfile
import unittest
from unittest.mock import patch


spec = importlib.util.spec_from_file_location("binary_release", Path(__file__).with_name("binary-release.py"))
release = importlib.util.module_from_spec(spec)
spec.loader.exec_module(release)


class ReleaseVerificationTest(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)
        self.context = self.root / "context"
        self.version = "v2.8.0-safrano.2026.11.4"
        self.environment = patch.dict(os.environ, {
            "BINARY_VERSION": "2026.11.4", "GITHUB_REPOSITORY": "owner/private",
            "BINARY_SOURCE_SHA": "a" * 40, "GITHUB_OUTPUT": str(self.root / "output"),
        })
        self.environment.start()
        self.addCleanup(self.environment.stop)

    def fixture(self, architecture=62, binary_name="vikunja"):
        binary = bytearray(64)
        binary[:6] = b"\x7fELF\x02\x01"
        struct.pack_into("<H", binary, 18, architecture)
        asset = "vikunja-" + self.version + "-linux-amd64.tar.gz"
        with tarfile.open(self.root / asset, "w:gz") as archive:
            for name, data in [(binary_name, binary), ("LICENSE", b"license"), ("ca-certificates.crt", b"certs")]:
                member = tarfile.TarInfo(name)
                member.size = len(data)
                archive.addfile(member, io.BytesIO(data))
        targets = {}
        for arch in ["amd64", "arm64"]:
            targets["linux/" + arch] = {
                "asset": "vikunja-" + self.version + "-linux-" + arch + ".tar.gz",
                "sha256": release.digest(self.root / asset),
                "binary_sha256": hashlib.sha256(binary).hexdigest(),
            }
        (self.root / "manifest.json").write_text(json.dumps({
            "schema": 1, "version": self.version, "repository": "owner/private",
            "source_commit": "a" * 40, "targets": targets,
        }))
        (self.root / "SHA256SUMS").write_text("".join(item["sha256"] + "  " + item["asset"] + "\n" for item in targets.values()))
        return self.root / asset

    def test_verified_amd64_is_packaged(self):
        self.fixture()
        release.verify(self.root, self.context)
        self.assertEqual({p.name for p in self.context.iterdir()}, release.FILES | {"tmp"})

    def test_modified_asset_is_rejected(self):
        asset = self.fixture()
        with asset.open("ab") as output:
            output.write(b"modified")
        with self.assertRaisesRegex(ValueError, "checksum mismatch"):
            release.verify(self.root, self.context)
        self.assertFalse(self.context.exists())

    def test_other_architecture_is_rejected(self):
        self.fixture(architecture=183)
        with self.assertRaisesRegex(ValueError, "architecture"):
            release.verify(self.root, self.context)

    def test_archive_traversal_is_rejected(self):
        self.fixture(binary_name="../outside")
        with self.assertRaisesRegex(ValueError, "archive members"):
            release.verify(self.root, self.context)
        self.assertFalse((self.root / "outside").exists())

    def test_moved_release_tag_is_rejected(self):
        self.fixture()
        with patch.dict(os.environ, {"BINARY_SOURCE_SHA": "b" * 40}):
            with self.assertRaisesRegex(ValueError, "source disagree"):
                release.verify(self.root, self.context)


if __name__ == "__main__":
    unittest.main()
