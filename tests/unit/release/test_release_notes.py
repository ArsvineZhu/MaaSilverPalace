"""Version selection for pending stable releases and incremental Beta notes."""

from __future__ import annotations

import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import Mock, patch

from scripts.render_release_notes import compute_next_version, find_previous_tag, render_release_notes


class ReleaseVersionTests(unittest.TestCase):
    def test_download_table_keeps_macos_row_inside_table(self) -> None:
        root = Path(__file__).resolve().parents[3]
        version = "1.1.3"
        for beta in (False, True):
            for has_macos in (False, True):
                with self.subTest(beta=beta, has_macos=has_macos), TemporaryDirectory() as tmp:
                    dist = Path(tmp)
                    for name in (
                        f"MaaSilverPalace-Setup-win-x86_64-{version}.zip",
                        f"MaaSilverPalace-win-x86_64-{version}.zip",
                        f"MaaSilverPalace-linux-x86_64-{version}.zip",
                        "SHA256SUMS.txt",
                    ):
                        (dist / name).write_bytes(b"fixture")
                    if has_macos:
                        (dist / f"MaaSilverPalace-macos-arm64-{version}.zip").write_bytes(b"fixture")
                    output = dist / "notes.md"
                    with (
                        patch("scripts.render_release_notes.build_beta_summary", return_value=("- Test", "")),
                        patch("scripts.render_release_notes._extract_version_body", return_value="- Test"),
                    ):
                        render_release_notes(root, version, dist, "1.1.2", output, beta=beta)
                    lines = output.read_text(encoding="utf-8").splitlines()
                    linux = next(i for i, line in enumerate(lines) if "**Linux x86_64**" in line)
                    self.assertIn("**macOS Apple Silicon**", lines[linux + 1])
                    self.assertEqual(lines[linux + 1].count("|"), 4 if beta else 5)
                    self.assertEqual("macos-arm64" in lines[linux + 1], has_macos)

    @patch("scripts.render_release_notes._git_tags", return_value=["1.1.0", "1.0.1-beta.20261230.7527"])
    @patch("scripts.render_release_notes.read_base_version", return_value="1.1.1")
    def test_pending_release_uses_its_declared_version(self, _base: Mock, _tags: Mock) -> None:
        self.assertTrue(compute_next_version(Path(".")).startswith("1.1.1-beta."))
        self.assertEqual(
            find_previous_tag(Path("."), current_version="1.1.1-beta.20261231.1000", channel="beta"),
            "1.1.0",
        )

    @patch("scripts.render_release_notes._git_tags", return_value=["1.1.1", "1.1.2-beta.20261231.1000"])
    @patch("scripts.render_release_notes.read_base_version", return_value="1.1.1")
    def test_published_version_advances_to_next_patch(self, _base: Mock, _tags: Mock) -> None:
        self.assertTrue(compute_next_version(Path(".")).startswith("1.1.2-beta."))
        self.assertEqual(
            find_previous_tag(Path("."), current_version="1.1.2-beta.20261231.1001", channel="beta"),
            "1.1.2-beta.20261231.1000",
        )
