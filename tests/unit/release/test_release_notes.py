"""Version selection for pending stable releases and incremental Beta notes."""

from __future__ import annotations

import unittest
from pathlib import Path
from unittest.mock import Mock, patch

from scripts.render_release_notes import compute_next_version, find_previous_tag


class ReleaseVersionTests(unittest.TestCase):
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
