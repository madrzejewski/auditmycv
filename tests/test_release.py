"""Release inputs remain single values at the shell and Make boundaries."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[1]


class ReleaseTests(unittest.TestCase):
    def test_release_version(self):
        for value in ("0.1.0", "12.34.567", "", "1.2", "v1.2.3", "1.2.3\n", "1.2.3\nnotes", "1.2.3\r"):
            with self.subTest(value=value):
                result = subprocess.run(
                    ["sh", "scripts/release/release-version.sh", value],
                    cwd=ROOT, capture_output=True, text=True,
                )
                valid = value in ("0.1.0", "12.34.567")
                self.assertEqual(result.returncode == 0, valid)
                self.assertEqual(result.stdout, value + "\n" if valid else "")

    def test_registry_inspection(self):
        image = "registry.example.org/team/atscan-analyzer:2.2.2"
        with tempfile.TemporaryDirectory() as directory:
            docker = Path(directory) / "docker"
            docker.write_text('#!/bin/sh\nprintf "%s\\n" "$DIAGNOSTIC" >&2\nexit "$CODE"\n')
            docker.chmod(0o755)
            for code, diagnostic, state in (
                (0, "", "present"), (1, f"ERROR: {image}: not found", "missing"),
                (1, "ERROR: network unavailable", None), (1, "401 Unauthorized", None),
                (1, "ERROR: another/image: not found", None),
            ):
                with self.subTest(diagnostic=diagnostic):
                    env = dict(os.environ, PATH=directory + os.pathsep + os.environ["PATH"],
                               CODE=str(code), DIAGNOSTIC=diagnostic)
                    result = subprocess.run(["sh", "scripts/release/engine-tag-state.sh", image],
                                            cwd=ROOT, env=env, capture_output=True, text=True)
                    self.assertEqual(result.returncode == 0, state is not None)
                    self.assertEqual(result.stdout.strip(), state or "")

    def test_site_build_arguments_are_literal(self):
        with tempfile.TemporaryDirectory() as directory:
            docker = Path(directory) / "docker"
            docker.write_text(
                "#!/usr/bin/env python3\nimport json, sys\nprint(json.dumps(sys.argv[1:]))\n"
            )
            docker.chmod(0o755)
            url = "https://example.org/source?q=one&label=$(VERSION)"
            env = dict(os.environ, PATH=directory + os.pathsep + os.environ["PATH"])
            result = subprocess.run(
                ["make", "-s", "images", "VERSION=1.2.3", "PUBLIC_REPO_URL=" + url],
                cwd=ROOT, env=env, capture_output=True, text=True, check=True,
            )
            builds = [json.loads(line) for line in result.stdout.splitlines()]
            self.assertEqual(len(builds), 4)
            self.assertIn("PUBLIC_REPO_URL=" + url, builds[-1])

    def test_release_uses_the_workflow_owner_and_source(self):
        source = "https://github.com/example-owner/cv-fork"
        registry = "ghcr.io/example-owner"
        with tempfile.TemporaryDirectory() as directory:
            docker = Path(directory) / "docker"
            docker.write_text(
                "#!/usr/bin/env python3\nimport json, sys\n"
                "if sys.argv[1:4] == ['buildx', 'imagetools', 'inspect']:\n"
                "    print(f'ERROR: {sys.argv[-1]}: not found', file=sys.stderr)\n"
                "    sys.exit(1)\n"
                "print(json.dumps(sys.argv[1:]))\n"
            )
            docker.chmod(0o755)
            env = dict(os.environ, PATH=directory + os.pathsep + os.environ["PATH"],
                       REGISTRY=registry, SOURCE_URL=source, VERSION="1.0.1")
            result = subprocess.run(["make", "-s", "push", "release-engine"], cwd=ROOT, env=env,
                                    capture_output=True, text=True, check=True)
            commands = [json.loads(line) for line in result.stdout.splitlines() if line.startswith("[")]
            builds = [args for args in commands if args[0] == "build"]
            self.assertEqual(len(builds), 5)
            for args in builds:
                self.assertIn("org.opencontainers.image.source=" + source, args)
            pushes = {args[1] for args in commands if args[0] == "push"}
            engine = (ROOT / "analyzer/VERSION").read_text().strip()
            wanted = {f"{registry}/atscan-{name}:1.0.1" for name in ("api", "worker", "runner", "web")}
            self.assertEqual(pushes, wanted | {f"{registry}/atscan-analyzer:{engine}"})


if __name__ == "__main__":
    unittest.main()
