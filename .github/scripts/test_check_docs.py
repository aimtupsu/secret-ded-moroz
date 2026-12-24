import tempfile
import unittest
from pathlib import Path

from check_docs import check


class ProjectDocs(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        tasks = self.root / "tasks"
        tasks.mkdir()
        self.index = tasks / "README.md"
        self.index.write_text("| 01 | [First](01-first.md) |\n", encoding="utf-8")
        (tasks / "01-first.md").write_text("- ID: 01\n", encoding="utf-8")

    def errors(self):
        return list(check(self.root, sorted(self.root.rglob("*.md"))))

    def test_missing_file(self):
        (self.root / "readme.md").write_text("[Missing](gone.md#part)")
        self.assertIn("gone.md", " ".join(self.errors()))

    def test_unlisted_task(self):
        (self.root / "tasks/02-next.md").write_text("- ID: 02")
        self.assertIn("02-next.md", " ".join(self.errors()))

    def test_duplicate_id(self):
        (self.root / "tasks/01-other.md").write_text("- ID: 01")
        with self.index.open("a") as stream:
            stream.write("| 01 | [Other](01-other.md) |\n")
        self.assertIn("01", " ".join(self.errors()))

    def test_mismatched_index_id(self):
        self.index.write_text("| 02 | [First](01-first.md) |\n")
        self.assertTrue(self.errors())

    def test_mismatched_task_id(self):
        (self.root / "tasks/01-first.md").write_text("- ID: 02")
        self.assertTrue(self.errors())

    def test_link_to_existing_file_and_examples(self):
        (self.root / "a b.md").write_text(
            "[File](a%20b.md#intro) [Web](https://example.org/) [Here](#intro)\n"
            "`[Example](missing.md)`\n```md\n[Example](missing.md)\n```\n"
        )
        self.assertEqual([], self.errors())
