"""Build both native YApi .dbxp packages from the same source."""
import hashlib
import json
import os
from pathlib import Path
import struct
import subprocess
import tempfile
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo


ROOT = Path(__file__).resolve().parent
DIST = ROOT / "dist"


def encode(value):
    return (json.dumps(value, ensure_ascii=False, indent=2) + "\n").encode()


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def package(target, goos, arch):
    manifest = json.loads((ROOT / "manifest.json").read_bytes())
    binary = "dbx-plugin-yapi" + (".exe" if goos == "windows" else "")
    entry = f"bin/{target}/{binary}"
    manifest["entrypoints"]["backend"]["executable"] = entry
    name = f"{manifest['id']}-{manifest['version']}-{target}.dbxp"
    with tempfile.TemporaryDirectory(dir=DIST) as directory:
        temp = Path(directory)
        subprocess.run(
            ["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
             "-ldflags", "-s -w", "-o", str(temp / binary), "."],
            cwd=ROOT / "backend", check=True,
            env=dict(os.environ, GOOS=goos, GOARCH=arch, CGO_ENABLED="0"),
        )
        executable = (temp / binary).read_bytes()
        if goos == "windows":
            pe = struct.unpack_from("<I", executable, 0x3c)[0]
            assert executable[:2] == b"MZ" and executable[pe:pe + 6] == b"PE\0\0\x64\x86"
        else:
            assert struct.unpack_from("<II", executable) == (0xfeedfacf, 0x0100000c)
        files = {"manifest.json": encode(manifest), entry: executable}
        for folder in ("assets", "ui"):
            for src in (ROOT / folder).rglob("*"):
                if src.is_file() and not src.name.startswith("."):
                    files[src.relative_to(ROOT).as_posix()] = src.read_bytes()
        files["checksums.json"] = encode({"algorithm": "sha256", "files": {
            path: sha256(data) for path, data in sorted(files.items())
        }})
        archive = temp / name
        with ZipFile(archive, "w") as output:
            for path, data in sorted(files.items()):
                info = ZipInfo(path)
                info.create_system = 3
                info.external_attr = (0o100755 if path == entry else 0o100644) << 16
                output.writestr(info, data, compress_type=ZIP_DEFLATED)
        with ZipFile(archive) as check:
            digests = json.loads(check.read("checksums.json"))["files"]
            assert set(check.namelist()) == {*digests, "checksums.json"}
            assert all(sha256(check.read(p)) == digest for p, digest in digests.items())
        archive.replace(DIST / name)
    return f"{sha256((DIST / name).read_bytes())}  {name}"


if __name__ == "__main__":
    DIST.mkdir(exist_ok=True)
    checksums = [package("darwin-arm64", "darwin", "arm64"), package("windows-x64", "windows", "amd64")]
    (DIST / "SHA256SUMS").write_text("\n".join(checksums) + "\n", encoding="utf-8")
    print("\n".join(checksums))
    manifest = json.loads((ROOT / "manifest.json").read_bytes())
    release = {"plugin": {key: manifest[key] for key in ("id", "name", "description", "publisher", "version", "permissions")},
               "artifacts": []}
    for target in ("darwin-arm64", "windows-x64"):
        stem = f"{manifest['id']}-{manifest['version']}-{target}"
        package_path = DIST / f"{stem}.dbxp"
        artifact = {"target": target, "url": package_path.name,
                    "sha256": sha256(package_path.read_bytes()), "size": package_path.stat().st_size}
        (DIST / f"{stem}.artifact.json").write_bytes(encode(artifact))
        release["artifacts"].append(artifact)
    (DIST / "release-candidates.json").write_bytes(encode(release))
