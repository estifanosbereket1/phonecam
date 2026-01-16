#!/bin/sh
# Launches the PhoneCam tray at login. The daemon (spawned by the tray) prints a line per
# decoded frame to stdout, so we drop stdout to /dev/null and keep only errors in a small,
# truncated-each-login log. Finds the tray binary relative to this script so it keeps working
# wherever the project lives.
DIR="$(cd "$(dirname "$0")" && pwd)"
mkdir -p "$HOME/.cache"
exec "$DIR/phonecam-tray" >/dev/null 2>"$HOME/.cache/phonecam-tray.log"
# updated
# refactor
# kill fix
