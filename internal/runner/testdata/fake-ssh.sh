#!/bin/sh
# Test double for the ssh binary, used by internal/runner tests.
# Behavior is controlled via environment variables set by the test:
#   FAKE_SSH_MODE=echo   -> print argv (space-joined) to stdout, exit 0
#   FAKE_SSH_MODE=exit   -> exit with code $FAKE_SSH_EXIT_CODE
#   FAKE_SSH_MODE=sleep  -> sleep $FAKE_SSH_SLEEP_SECONDS then exit 0
#   FAKE_SSH_MODE=stderr -> print argv to stderr, exit 1

case "$FAKE_SSH_MODE" in
  echo)
    echo "$@"
    ;;
  exit)
    exit "${FAKE_SSH_EXIT_CODE:-0}"
    ;;
  sleep)
    sleep "${FAKE_SSH_SLEEP_SECONDS:-5}"
    ;;
  stderr)
    echo "$@" >&2
    exit 1
    ;;
  *)
    echo "fake-ssh.sh: unknown FAKE_SSH_MODE=$FAKE_SSH_MODE" >&2
    exit 2
    ;;
esac
