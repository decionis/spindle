#!/usr/bin/env python3
"""Offline tests for scripts/winget_manifest.py. Run: python3 scripts/test_winget_manifest.py"""
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import winget_manifest as wm  # noqa: E402

EXAMPLE = wm.ROOT / "packaging" / "winget" / "manifests" / "d" / "Decionis" / "Spindle" / "0.11.0"
X64 = "890FCADADE7DEC5728211F6BCB144ABE052D8BE5561CB1F5CDB7D34FB9E09661"
ARM = "6C9258501DDF5536F878F01D778E91B593970DC5CE19A574461D82BAA25F8CC9"


def checksums(version, x64=X64, arm=ARM):
    return (
        "%s  spindle_%s_linux_amd64.tar.gz\n" % ("a" * 64, version)
        + "%s  spindle_%s_windows_amd64.zip\n" % (x64.lower(), version)
        + "%s  spindle_%s_windows_arm64.zip\n" % (arm.lower(), version)
    )


class RenderTest(unittest.TestCase):
    def test_0_11_0_matches_the_checked_in_first_submission(self):
        got = wm.render("0.11.0", checksums("0.11.0"))
        for name in wm.FILES:
            self.assertEqual((EXAMPLE / name).read_text(encoding="utf-8"), got[name], name)

    def test_new_version_changes_version_urls_and_hashes_only(self):
        got = wm.render("1.2.3", checksums("1.2.3", "B" * 64, "C" * 64))
        inst = got["Decionis.Spindle.installer.yaml"]
        self.assertIn("PackageVersion: 1.2.3", inst)
        self.assertIn("releases/download/v1.2.3/spindle_1.2.3_windows_amd64.zip", inst)
        self.assertIn("InstallerSha256: " + "B" * 64, inst)
        self.assertIn("InstallerSha256: " + "C" * 64, inst)
        self.assertNotIn("0.11.0", "".join(got.values()))

    def test_missing_zip_checksum_is_an_error(self):
        text = "\n".join(l for l in checksums("1.2.3").splitlines() if "arm64" not in l)
        with self.assertRaisesRegex(ValueError, "windows_arm64.zip"):
            wm.render("1.2.3", text)

    def test_checksum_for_another_version_is_not_used(self):
        with self.assertRaises(ValueError):
            wm.render("1.2.4", checksums("1.2.3"))

    def test_prerelease_and_v_prefix_are_refused(self):
        for bad in ("v1.2.3", "1.2.3-rc.1", "1.2", ""):
            with self.assertRaises(ValueError, msg=bad):
                wm.render(bad, checksums("1.2.3"))

    def test_bad_repo_is_refused(self):
        with self.assertRaises(ValueError):
            wm.render("1.2.3", checksums("1.2.3"), repo="a/b/../c")

    def test_cli_writes_three_lf_files(self):
        with tempfile.TemporaryDirectory() as d:
            ck = Path(d) / "checksums.txt"
            ck.write_text(checksums("0.11.0"))
            out = Path(d) / "out"
            self.assertEqual(0, wm.main(["render", "--version", "0.11.0", "--checksums", str(ck), "--out", str(out)]))
            for name in wm.FILES:
                self.assertEqual((EXAMPLE / name).read_bytes(), (out / name).read_bytes())

    def test_cli_fails_on_unknown_version(self):
        with tempfile.TemporaryDirectory() as d:
            ck = Path(d) / "checksums.txt"
            ck.write_text(checksums("0.11.0"))
            r = subprocess.run([sys.executable, wm.__file__, "render", "--version", "9.9.9",
                                "--checksums", str(ck), "--out", str(Path(d) / "o")],
                               capture_output=True, text=True)
            self.assertEqual(1, r.returncode)
            self.assertIn("no SHA-256", r.stderr)


if __name__ == "__main__":
    unittest.main()
