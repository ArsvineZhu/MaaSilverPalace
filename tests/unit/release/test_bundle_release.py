"""Release layout consumed by MXU's full updater."""

from __future__ import annotations

import stat
import tarfile
import tempfile
import unittest
import zipfile
from io import BytesIO
from pathlib import Path

from scripts.bundle_release import (
    TARGETS,
    _sha256_file,
    _write_bootstrap_manifest,
    _zip_directory,
    install_mxu,
)


class ReleaseArchiveTests(unittest.TestCase):
    def test_mxu_portable_entries(self) -> None:
        for platform, entry in (
            ("linux-x86_64", "mxu"),
            ("macos-arm64", "mxu.app/Contents/MacOS/mxu"),
        ):
            with self.subTest(platform=platform), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                archive = root / "mxu.tar.gz"
                with tarfile.open(archive, "w:gz") as tar:
                    info = tarfile.TarInfo(entry)
                    info.size = 3
                    tar.addfile(info, BytesIO(b"gui"))
                stage = root / "stage"
                result = install_mxu(archive, stage, TARGETS[platform], root, root)
                self.assertEqual(result.name, "MaaSilverPalace")
                self.assertEqual(result.read_bytes(), b"gui")
                self.assertEqual(list(stage.iterdir()), [result])

    def test_online_manifest_uses_full_archive_digest(self) -> None:
        import json

        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            archive = root / "MaaSilverPalace-win-x86_64-1.2.3.zip"
            archive.write_bytes(b"full archive")
            _write_bootstrap_manifest(root / "online", archive, "1.2.3")
            manifest = json.loads((root / "online/setup/bootstrap_manifest.json").read_text(encoding="utf-8"))
            self.assertEqual(manifest["sha256"], _sha256_file(archive))
            self.assertEqual(manifest["name"], archive.name)
            self.assertTrue(manifest["urls"][-1].endswith(f"/1.2.3/{archive.name}"))

    def test_archive_has_application_root_and_preserves_unix_executability(self) -> None:
        for unix_exec in (False, True):
            with self.subTest(unix_exec=unix_exec), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                source = root / "MaaSilverPalace-1.1.0"
                source.mkdir()
                (source / "interface.json").write_text('{"version": "1.1.0"}', encoding="utf-8")
                (source / "agent").mkdir()
                agent = source / "agent" / ("maasp" if unix_exec else "maasp.exe")
                agent.write_bytes(b"agent")
                archive = root / "release.zip"
                _zip_directory(source, archive, unix_exec=unix_exec)

                with zipfile.ZipFile(archive) as bundle:
                    self.assertEqual(set(bundle.namelist()), {"interface.json", f"agent/{agent.name}"})
                    self.assertEqual(bundle.read("interface.json"), b'{"version": "1.1.0"}')
                    self.assertEqual(bundle.read(f"agent/{agent.name}"), b"agent")
                    if unix_exec:
                        mode = bundle.getinfo(f"agent/{agent.name}").external_attr >> 16
                        self.assertTrue(mode & stat.S_IXUSR)


if __name__ == "__main__":
    unittest.main()
