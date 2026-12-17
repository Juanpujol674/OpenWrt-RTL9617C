"""Exercise the boot hook without a router or real sysfs writes."""
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
import unittest

SCRIPT = Path(__file__).resolve().parents[2] / "package/rtl9617c-fxs-sip/files/tyvoice-bootfix"
IDLE = """chip=PEF31001 ac=600r
state=standby hw_state=0x02 swctrl=0x00
hook=0 hook_events=0 ring=0 tone=off dial_tone=dial auto_mode=1 loopback=0
rx_frames=100 faults=0
"""


class BootFixTest(unittest.TestCase):
    def test_only_registered_idle_line(self):
        script = SCRIPT.read_text().replace("/sys/class/fxs/fxs0", ".")
        script = script.replace("/var/run/tyvoice.state", "./status").replace("remaining=180", "remaining=5")
        with TemporaryDirectory() as tmp:
            d = Path(tmp)
            for name, value in (("stats", IDLE), ("status", "REGISTERED"), ("hook", "0"),
                                ("ring", "0"), ("tone", "untouched")):
                (d / name).write_text(value, newline="\n")
            shell = """
sleep() { :; }
logger() { echo "$*"; }
uci() { case "$3" in tyvoice.main.enabled) echo 1;; *) echo 0;; esac; }
restore_idle_feed
fxs=.
"""
            for old, new in (("hook=0", "hook=1"), ("hook_events=0", "hook_events=2"),
                             ("ring=0", "ring=1"), ("loopback=0", "loopback=1"),
                             ("auto_mode=1", "auto_mode=0"), ("faults=0", "faults=10"),
                             ("standby", "disconnect"), ("PEF31001", "PEF31002"),
                             ("tone=off", "tone=dial"), ("0x02", "0x03")):
                shell += "printf '%s' '" + IDLE.replace(old, new) + "' > stats\n"
                shell += "if idle_pef; then echo unexpected-" + new + "; fi\n"
            shell += "printf '%s' '" + IDLE + "' > stats\necho OFF_HOOK > status\n"
            shell += "if idle_pef; then echo unexpected-busy; fi\n"
            proc = subprocess.run(["sh", "-s"], input=(script + shell).encode(),
                                  cwd=d, stdout=subprocess.PIPE, check=True)
            self.assertEqual(proc.stdout.strip(), b"-t tyvoice-bootfix PEF31001 idle feed refresh requested")
            self.assertEqual((d / "ring").read_text(), "0\n")
            self.assertEqual((d / "tone").read_text(), "off\n")
