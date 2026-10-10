#!/usr/bin/env python3

import hashlib
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

import host_backend_launcher as launcher


SCRIPT = Path(__file__).with_name("host_backend_launcher.py").resolve()
VERSION = "v1.1.14"
COMMIT = "a" * 40


class HostBackendLauncherTests(unittest.TestCase):
    def test_nul_separated_proc_blob_is_not_replayed_as_one_env_value(self):
        raw = b"HOME=/root\x00PATH=/usr/bin\x00LANG=C\x00"
        # This models the old delimiter typo: b"\\0" means two characters.
        malformed = raw.split(b"\\0")
        self.assertEqual(len(malformed), 1)
        key, separator, value = malformed[0].partition(b"=")
        self.assertEqual((key, separator), (b"HOME", b"="))
        with self.assertRaisesRegex(launcher.PreflightError, "HOME"):
            launcher.validate_env({key.decode(): value.decode(errors="replace")})

    def test_rejects_nul_in_argument_or_forwarded_environment(self):
        with self.assertRaisesRegex(launcher.PreflightError, "argument 0"):
            launcher.validate_argv(["bad\x00arg"])
        with self.assertRaisesRegex(launcher.PreflightError, "PATH"):
            launcher.make_child_env({"PATH": "/bin\x00/evil"}, Path("/tmp"))

    def test_dotenv_nul_reports_key_without_value(self):
        with tempfile.TemporaryDirectory() as temp:
            env_file = Path(temp) / ".env"
            env_file.write_bytes(b"POSTGRES_DSN=private\x00value\nJWT_SECRET=also-private\n")
            with self.assertRaisesRegex(launcher.PreflightError, "POSTGRES_DSN") as caught:
                launcher.inspect_dotenv(env_file)
            self.assertNotIn("private", str(caught.exception))

    def test_health_url_and_release_identity_are_restricted(self):
        launcher.validate_health_url("http://127.0.0.1:8080/health")
        with self.assertRaisesRegex(launcher.PreflightError, "loopback"):
            launcher.validate_health_url("http://example.invalid:8080/health")
        with self.assertRaisesRegex(launcher.PreflightError, "plain HTTP"):
            launcher.validate_health_url("https://127.0.0.1:8080/health")
        launcher.validate_release_identity(VERSION, COMMIT)
        with self.assertRaisesRegex(launcher.PreflightError, "version"):
            launcher.validate_release_identity("1.1.14", COMMIT)
        with self.assertRaisesRegex(launcher.PreflightError, "commit"):
            launcher.validate_release_identity(VERSION, "not-a-git-sha")

    def test_exec_revalidation_failure_is_written_to_attempt_log(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            cwd = root / "backend"
            cwd.mkdir()
            env_file = cwd / ".env"
            env_file.write_text("POSTGRES_DSN=dummy\nJWT_SECRET=dummy\n", encoding="utf-8")
            binary = cwd / "noop"
            marker = root / "backend-was-executed"
            binary.write_text(f"#!/bin/sh\ntouch '{marker}'\n", encoding="utf-8")
            binary.chmod(0o700)
            log = root / "attempt" / "backend.log"
            log.parent.mkdir()
            health = "http://127.0.0.1:8080/health"
            preflight = subprocess.run(
                [sys.executable, str(SCRIPT), "preflight", "--binary", str(binary), "--cwd", str(cwd),
                 "--log", str(log), "--health-url", health,
                 "--expected-version", VERSION, "--expected-commit", COMMIT],
                text=True, capture_output=True, check=False,
            )
            self.assertEqual(preflight.returncode, 0, preflight.stderr)

            # Model an unexpected file change after pre-stop preflight.
            env_file.write_bytes(b"POSTGRES_DSN=must-not-log\x00value\nJWT_SECRET=dummy\n")
            result = subprocess.run(
                [sys.executable, str(SCRIPT), "exec", "--binary", str(binary), "--cwd", str(cwd),
                 "--log", str(log), "--health-url", health,
                 "--expected-version", VERSION, "--expected-commit", COMMIT],
                text=True, capture_output=True, check=False,
            )
            self.assertEqual(result.returncode, 2)
            self.assertEqual(result.stderr, "")
            content = log.read_text(encoding="utf-8")
            self.assertIn("PRE-EXEC VALIDATION: FAIL", content)
            self.assertIn("POSTGRES_DSN", content)
            self.assertNotIn("must-not-log", content)
            self.assertFalse(marker.exists(), "binary must not execute after preflight failure")

    def test_failed_exec_leaves_error_in_dedicated_log(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            cwd = root / "backend"
            cwd.mkdir()
            (cwd / ".env").write_text("POSTGRES_DSN=dummy\nJWT_SECRET=dummy\n", encoding="utf-8")
            binary = cwd / "not-an-executable-format"
            binary.write_bytes(b"this is not an executable format\n")
            binary.chmod(0o700)
            log = root / "attempt" / "backend.log"
            log.parent.mkdir()
            result = subprocess.run(
                [sys.executable, str(SCRIPT), "exec", "--binary", str(binary), "--cwd", str(cwd),
                 "--log", str(log), "--health-url", "http://127.0.0.1:8080/health",
                 "--expected-version", VERSION, "--expected-commit", COMMIT],
                text=True, capture_output=True, check=False,
            )
            self.assertEqual(result.returncode, 1)
            self.assertEqual(result.stderr, "")
            content = log.read_text(encoding="utf-8")
            self.assertIn("PRE-EXEC VALIDATION: PASS", content)
            self.assertIn("exec failed: OSError: Exec format error", content)

    def test_preflight_exec_pid_cwd_environment_and_separate_log(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            cwd = root / "backend"
            cwd.mkdir()
            env_file = cwd / ".env"
            env_file.write_text("POSTGRES_DSN=dummy\nJWT_SECRET=dummy-secret-not-used\n", encoding="utf-8")
            binary = cwd / "smoke-executable"
            binary.write_text(
                "#!/bin/sh\nprintf 'PID=%s OUT cwd=%s path=%s arg=%s\\n' \"$$\" \"$PWD\" \"$PATH\" \"$1\"\n"
                "printf 'ERR smoke-stderr\\n' >&2\n",
                encoding="utf-8",
            )
            binary.chmod(0o700)
            log = root / "attempt" / "backend-smoke.log"
            log.parent.mkdir()
            digest = hashlib.sha256(binary.read_bytes()).hexdigest()
            health = "http://127.0.0.1:8080/health"

            preflight = subprocess.run(
                [sys.executable, str(SCRIPT), "preflight", "--binary", str(binary), "--cwd", str(cwd),
                 "--log", str(log), "--env-file", str(env_file), "--health-url", health,
                 "--expected-version", VERSION, "--expected-commit", COMMIT,
                 "--expected-sha256", digest],
                text=True, capture_output=True, check=False,
            )
            self.assertEqual(preflight.returncode, 0, preflight.stderr)
            self.assertIn("PRE-EXEC VALIDATION: PASS", preflight.stdout)
            self.assertIn("child_env_keys", preflight.stdout)

            proc = subprocess.Popen(
                [sys.executable, str(SCRIPT), "exec", "--binary", str(binary), "--cwd", str(cwd),
                 "--log", str(log), "--env-file", str(env_file), "--health-url", health,
                 "--expected-version", VERSION, "--expected-commit", COMMIT,
                 "--expected-sha256", digest, "--", "offline-ok"],
                cwd=root, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
            )
            captured_pid = proc.pid
            stdout, stderr = proc.communicate(timeout=10)
            self.assertEqual(proc.returncode, 0, f"pid={captured_pid} stdout={stdout} stderr={stderr}")
            self.assertEqual(stdout, "")
            self.assertEqual(stderr, "")
            content = log.read_text(encoding="utf-8")
            self.assertIn("PRE-EXEC VALIDATION: PASS", content)
            self.assertIn(f"PID={captured_pid} OUT cwd={cwd}", content)
            self.assertIn(f"OUT cwd={cwd}", content)
            self.assertIn("arg=offline-ok", content)
            self.assertIn("ERR smoke-stderr", content)
            self.assertNotIn("embedded null byte", content.lower())
            self.assertTrue(captured_pid > 0)
            self.assertEqual(log.stat().st_mode & 0o777, 0o600)
            print(f"offline smoke pid={captured_pid} exit={proc.returncode} log={log.name}")


if __name__ == "__main__":
    unittest.main(verbosity=2)
