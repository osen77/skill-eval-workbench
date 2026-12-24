import io
import os
import tempfile
import unittest
import zipfile
from pathlib import Path
from team_client import extract_pack, multipart, zip_directory


class TeamClientTest(unittest.TestCase):
    def test_zip_skips_noise_and_rejects_symlinks(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp) / "skill"
            (root / "references").mkdir(parents=True)
            (root / "SKILL.md").write_text("---\nname: x\n---")
            (root / "references" / "a.md").write_text("ref")
            (root / ".git").mkdir(); (root / ".git" / "HEAD").write_text("ref")
            (root / ".DS_Store").write_text("")
            names = zipfile.ZipFile(io.BytesIO(zip_directory(root))).namelist()
            self.assertEqual(sorted(names), ["SKILL.md", "references/a.md"])
            os.symlink(Path(tmp) / "outside", root / "leak.md")
            with self.assertRaises(RuntimeError):
                zip_directory(root)

    def test_extract_rejects_traversal_and_nonempty_target(self):
        buffer = io.BytesIO()
        with zipfile.ZipFile(buffer, "w") as archive:
            archive.writestr("../escape.txt", "x")
        with tempfile.TemporaryDirectory() as tmp:
            with self.assertRaises(RuntimeError):
                extract_pack(buffer.getvalue(), Path(tmp) / "out")
            good = io.BytesIO()
            with zipfile.ZipFile(good, "w") as archive:
                archive.writestr("JUDGE.md", "guide")
                archive.writestr("artifacts/p01.png", "png")
            target = extract_pack(good.getvalue(), Path(tmp) / "pack")
            self.assertEqual((target / "JUDGE.md").read_text(), "guide")
            with self.assertRaises(RuntimeError):
                extract_pack(good.getvalue(), target)

    def test_multipart_has_fields_and_file(self):
        body, kind = multipart({"name": "v1"}, b"ZIP")
        self.assertIn(b'name="name"\r\n\r\nv1', body)
        self.assertIn(b'filename="upload.zip"', body)
        self.assertTrue(kind.startswith("multipart/form-data; boundary="))


if __name__ == "__main__":
    unittest.main()
