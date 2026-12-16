"""Offline tests for the RTL9617C profile and overlay helpers."""
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch
from zipfile import ZipFile

import firmware as fw


class FirmwareTest(unittest.TestCase):
    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.addCleanup(os.chdir, Path.cwd())
        os.chdir(tmp.name)
        self.boards = ["youhua_pt1500_h10_2p5g", "youhua_pt1570_h10_ct_2p5g",
                       "tianyi_tyfca1_2p5g", "tianyi_tyfza1_4ge_asic"]
        self.boards.extend(["youhua_pt1570_h10_cu_2p5g", "youhua_pt1570_r10_4ge", "youhua_pt1500_h01_2p5g"])
        self.fxs = {self.boards[i] for i in (0, 1, 3, 4)}
        fw.IMAGE.parent.mkdir(parents=True)
        fw.IMAGE.write_text("".join(
            f"define Device/{b}\n  DEVICE_PACKAGES := " +
            ("$(RTL9617C_FXS_PACKAGES)" if b in self.fxs else "") +
            f"\nendef\nTARGET_DEVICES += {b}\n" for b in self.boards))

    def test_selection(self):
        for profile in self.boards + ["all"]:
            with self.subTest(profile=profile), patch.dict(os.environ, PROFILE=profile):
                boards = self.boards if profile == "all" else [profile]
                fw.CONFIG.write_text("CONFIG_TARGET_PER_DEVICE_ROOTFS=y\n"
                                     "CONFIG_PACKAGE_luci-app-mini-diskmanager=y\n" +
                                     "".join(f"CONFIG_TARGET_DEVICE_rtl9617c_generic_DEVICE_{b}=y\n"
                                             for b in boards))
                fw.configure()
                before = fw.CONFIG.read_text()
                fw.configure()
                self.assertEqual(before, fw.CONFIG.read_text())
                self.assertEqual(fw.check(), boards)
                for b in boards:
                    entry = next((s for s in before.splitlines() if s.startswith(fw.PREFIX + b + "=")), "")
                    self.assertEqual(fw.SIP in entry, b in self.fxs)
                    self.assertEqual(fw.DISK in entry, b.startswith(fw.USB))
                if self.fxs.intersection(boards):
                    fw.CONFIG.write_text(before.replace(f"CONFIG_PACKAGE_{fw.SIP}=m", ""))
                    with self.assertRaises(SystemExit):
                        fw.check()
                self.assertNotIn("CONFIG_PACKAGE_luci-app-mini-diskmanager=y", before)

    def test_dashboard(self):
        for prefix in ("dist/", ""):
            with ZipFile("ui.zip", "w") as z:
                z.writestr(prefix + "index.html", "dashboard")
                z.writestr(prefix + "assets/main.js", prefix)
            fw.dashboard("ui.zip")
            self.assertEqual((Path("files") / fw.UI / "assets/main.js").read_text(), prefix)
        with ZipFile("ui.zip", "w") as z:
            z.writestr("dist/index.html", "ok")
            z.writestr("dist/../escape", "bad")
        with self.assertRaises(SystemExit):
            fw.dashboard("ui.zip")


if __name__ == "__main__":
    unittest.main()
