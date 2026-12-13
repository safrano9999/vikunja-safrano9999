"""Package/verify private release binaries; compilation runs only on GitHub runners."""
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import struct
import subprocess
import sys
import tarfile


ARCHES = {"amd64": 62, "arm64": 183}
FILES = {"vikunja", "ca-certificates.crt", "LICENSE"}
VERSION = re.compile(r"[0-9]{4}\.(?:[1-9]|1[0-2])\.[1-9][0-9]*\Z")


def require(condition, message):
    if not condition:
        raise ValueError(message)


def digest(path):
    with path.open("rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()


def check_elf(path, arch):
    with path.open("rb") as source:
        header = source.read(64)
    require(len(header) == 64 and header[:6] == b"\x7fELF\x02\x01", "Expected a 64-bit little-endian ELF binary")
    require(struct.unpack_from("<H", header, 18)[0] == ARCHES[arch], "Wrong binary architecture")


def version():
    value = os.environ["BINARY_VERSION"]
    require(VERSION.fullmatch(value), "Invalid binary version")
    return "v2.8.0-safrano." + value


def export_dockerfile():
    source = Path("Dockerfile").read_text()
    require(" AS apibuilder" in source, "Upstream Dockerfile no longer has the expected API builder")
    Path("/tmp/Dockerfile.binaries").write_text(source + """

# Export both architectures without assembling a runtime image.
FROM scratch AS release-binaries
COPY --from=apibuilder /build/vikunja-* /release/vikunja
COPY --from=apibuilder /etc/ssl/certs/ca-certificates.crt /release/ca-certificates.crt
COPY --from=apibuilder /go/src/code.vikunja.io/api/LICENSE /release/LICENSE
""")


def package():
    destination = Path("/tmp/binary-release")
    destination.mkdir()
    manifest = {
        "schema": 1,
        "repository": os.environ["GITHUB_REPOSITORY"],
        "source_commit": os.environ["GITHUB_SHA"],
        "version": version(),
        "targets": {},
    }
    for arch in ARCHES:
        root = Path("/tmp/binary-output") / ("linux_" + arch) / "release"
        require({p.name for p in root.iterdir()} == FILES, "Unexpected binary export contents")
        check_elf(root / "vikunja", arch)
        command = [str(root / "vikunja"), "version"]
        if arch == "arm64":
            command.insert(0, "qemu-aarch64")
        output = subprocess.check_output(command, text=True)
        require("Vikunja api version " + version() + "\n" in output, "Unexpected embedded binary version")
        print(arch + ": " + output.strip())
        asset = "vikunja-" + version() + "-linux-" + arch + ".tar.gz"
        with tarfile.open(destination / asset, "w:gz") as archive:
            for name in sorted(FILES):
                archive.add(root / name, arcname=name, recursive=False)
        manifest["targets"]["linux/" + arch] = {
            "asset": asset,
            "sha256": digest(destination / asset),
            "binary_sha256": digest(root / "vikunja"),
        }
    (destination / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
    (destination / "SHA256SUMS").write_text("".join(
        item["sha256"] + "  " + item["asset"] + "\n"
        for item in manifest["targets"].values()
    ))


def verify(root=Path("/tmp/binary-release"), context=Path("/tmp/image-context")):
    manifest = json.loads((root / "manifest.json").read_text())
    require(manifest["schema"] == 1, "Unknown manifest schema")
    require(manifest["repository"] == os.environ["GITHUB_REPOSITORY"], "Wrong source repository")
    require(manifest["source_commit"] == os.environ["BINARY_SOURCE_SHA"], "Release tag and binary source disagree")
    require(manifest["version"] == version(), "Wrong release version")
    require(set(manifest["targets"]) == {"linux/amd64", "linux/arm64"}, "Both release architectures are required")
    checksums = (root / "SHA256SUMS").read_text().splitlines()
    for arch in ARCHES:
        item = manifest["targets"]["linux/" + arch]
        require(item["asset"] == "vikunja-" + version() + "-linux-" + arch + ".tar.gz", "Unexpected asset name")
        require(item["sha256"] + "  " + item["asset"] in checksums, "Checksum manifest mismatch")
    item = manifest["targets"]["linux/amd64"]
    asset = root / item["asset"]
    require(digest(asset) == item["sha256"], "Release asset checksum mismatch")
    context.mkdir()
    with tarfile.open(asset, "r:gz") as archive:
        members = archive.getmembers()
        require(len(members) == len(FILES) and {m.name for m in members} == FILES, "Unexpected archive members")
        require(all(m.isfile() for m in members), "Archive links and special files are forbidden")
        for member in members:
            with archive.extractfile(member) as source, (context / member.name).open("wb") as target:
                shutil.copyfileobj(source, target)
    binary = context / "vikunja"
    check_elf(binary, "amd64")
    require(digest(binary) == item["binary_sha256"], "Extracted binary checksum mismatch")
    binary.chmod(0o755)
    (context / "tmp").mkdir(mode=0o1777)
    with open(os.environ["GITHUB_OUTPUT"], "a") as output:
        output.write("source_sha=" + manifest["source_commit"] + "\n")
        output.write("version=" + manifest["version"] + "\n")
    print("Verified release binary " + manifest["version"] + " from " + manifest["source_commit"])


if __name__ == "__main__":
    {"dockerfile": export_dockerfile, "package": package, "verify": verify}[sys.argv[1]]()
