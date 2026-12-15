"""Verify concurrent inputs through the analyzer's normal file entry point."""
import io
import json
import multiprocessing
import os
from pathlib import Path
import sys
import tempfile
import unittest

import atscan_analyzer
sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "tests" / "security"))
from mkpdf import pages, stream, text


def run_document(source, scratch, control):
    os.environ["TMPDIR"] = scratch
    tempfile.tempdir = None
    analyze = atscan_analyzer.analyze

    def wait_for_peer(path):
        control.send(path)
        control.recv()
        return analyze(path)

    atscan_analyzer.analyze = wait_for_peer
    sys.argv = ["analyzer", str(source)]
    sys.stdout = io.StringIO()
    atscan_analyzer.main()
    control.send(json.loads(sys.stdout.getvalue()))


class ConcurrentDocuments(unittest.TestCase):
    def test_distinct_reports_and_cleanup(self):
        names = ["Alice Example", "Robin Sample"]
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            jobs = []
            for name in names:
                source = root / (name + ".pdf")
                source.write_bytes(pages([stream(text([name.encode()]))]))
                parent, child = multiprocessing.Pipe()
                proc = multiprocessing.get_context("spawn").Process(target=run_document, args=(source, tmp, child))
                proc.start()
                child.close()
                jobs.append((parent, proc))
            try:
                paths = []
                for control, _ in jobs:
                    self.assertTrue(control.poll(10))
                    paths.append(Path(control.recv()))
                self.assertNotEqual(*paths)
                for i, (control, _) in enumerate(jobs):
                    self.assertTrue(paths[i].exists())
                    control.send(True)
                    self.assertTrue(control.poll(60))
                    report = control.recv()
                    self.assertTrue(report["ok"])
                    self.assertIn(names[i], report["text"])
                    self.assertNotIn(names[1-i], report["text"])
                    self.assertFalse(paths[i].exists())
            finally:
                for control, proc in jobs:
                    if proc.is_alive():
                        proc.terminate()
                    proc.join(5)
                    control.close()


if __name__ == "__main__":
    unittest.main()
