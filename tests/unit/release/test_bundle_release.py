"""Release layout consumed by MXU's full updater."""

from __future__ import annotations

import stat
import tempfile
import unittest
import zipfile
from pathlib import Path

from scripts.bundle_release import _zip_directory


class ReleaseArchiveTests(unittest.TestCase):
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
