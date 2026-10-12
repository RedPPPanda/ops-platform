# Host Binary Deployment

This guide covers upgrading an existing host-based installation that runs the
backend as a native binary. It is separate from the bundled container installer
described in `DEPLOYMENT.md`.

## Before the maintenance window

1. Download the official release bundle and its checksum file. Verify the
   archive checksum, then verify the bundle's `SHA256SUMS` after extraction.
2. Confirm the target architecture and inspect the release metadata for the
   expected version and full commit ID.
3. Stage the new backend binary on the same filesystem as the installed binary.
   Keep the current binary, frontend assets, runtime configuration, and the
   database recovery material required by the site's backup policy.
4. Create a private deployment-attempt directory and a dedicated log file for
   this release. The launcher creates the log with mode `0600`.
5. Run the launcher's `preflight` command against the staged binary before
   stopping the running backend. Preflight verifies the executable, checksum,
   working directory, working-directory `.env`, log path, arguments, controlled
   environment, expected release identity, and loopback health URL. It does not
   start the backend or connect to application services.

Example (replace placeholders with values from the verified release and the
local installation):

```bash
python3 "$RELEASE_DIR/scripts/host_backend_launcher.py" preflight \
  --binary "$STAGED_BACKEND" \
  --cwd "$BACKEND_WORKING_DIRECTORY" \
  --log "$ATTEMPT_DIRECTORY/backend-<version>-<timestamp>.log" \
  --health-url "http://127.0.0.1:<port>/health" \
  --expected-version "v<major>.<minor>.<patch>" \
  --expected-commit "<40-character-commit-id>" \
  --expected-sha256 "<backend-sha256>"
```

Do not stop the current service unless preflight passes.

## Controlled backend switch

1. Identify the process that owns the backend listener and record its executable,
   working directory, command line, and current health response. Do not trust a
   stale PID file by itself.
2. Send the existing backend a normal `SIGTERM`. Wait until that PID is gone
   **and** the backend port has no listener. If either condition fails, stop the
   rollout and investigate; do not start a second backend on the same runtime.
3. Atomically replace the installed binary from the staged file on the same
   filesystem, preserving the expected owner and executable mode.
4. Start the launcher from the backend working directory. Its `exec` command
   uses `os.execve`, so the launcher's PID becomes the backend PID. The backend
   loads application settings from its working-directory `.env`; the launcher
   passes only a small controlled base environment and does not reconstruct or
   replay another process's environment.

Example:

```bash
cd "$BACKEND_WORKING_DIRECTORY"
nohup python3 "$RELEASE_DIR/scripts/host_backend_launcher.py" exec \
  --binary "$INSTALLED_BACKEND" \
  --cwd "$BACKEND_WORKING_DIRECTORY" \
  --log "$ATTEMPT_DIRECTORY/backend-<version>-<timestamp>.log" \
  --health-url "http://127.0.0.1:<port>/health" \
  --expected-version "v<major>.<minor>.<patch>" \
  --expected-commit "<40-character-commit-id>" \
  --expected-sha256 "<backend-sha256>" &
backend_pid=$!
```

The launcher redirects both standard output and standard error to the dedicated
mode-`0600` log before executing the backend. Keep the PID returned by the
shell and verify that it remains alive.

## Post-start gates

Confirm all of the following before considering the backend switch complete:

- The recorded PID is the backend process, its executable resolves to the newly
  installed binary, and its working directory is the expected one.
- The backend port is listening and the listener belongs to that PID.
- A direct request to the configured loopback `/health` URL returns HTTP 200.
- The health response reports the expected version and commit and shows the
  required dependencies as healthy.
- The frontend and its static assets are served successfully after any planned
  frontend switch. Keep frontend replacement separate from the backend gate.

Do not use a reverse proxy or public address for the backend version gate.

## Failure and rollback safety

If the process exits, the listener belongs to another PID, or a health gate
fails, preserve the attempt log and probe output before taking further action.
Stop only the newly started backend, restore the saved application binary and
frontend if they were changed, then restart the previous backend using its
recorded working directory and launch environment. Verify its PID, listener, and
direct health response.

An application rollback does not by itself require restoring the database.
Do not restore a database dump unless there is evidence of database damage and
the data-loss window has been assessed. Preserve runtime configuration and
persistent data throughout an application rollback.

Never use the raw NUL-separated contents of `/proc/<pid>/environ` as a command
argument or environment value, and do not use an ad-hoc inline launcher. Run
preflight before stopping the existing service.
