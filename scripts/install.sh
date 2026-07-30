#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

go build -tags nvml -o gputils ./cmd/gputils

install -m 0755 gputils /usr/local/bin/gputils
install -d /etc/gputils
if [ ! -f /etc/gputils/config.yaml ]; then
    install -m 0640 config.example.yaml /etc/gputils/config.yaml
fi
install -m 0644 systemd/gputils.service /etc/systemd/system/gputils.service

systemctl daemon-reload
echo "installed. enable with: systemctl enable --now gputils"
