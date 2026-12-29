#!/bin/bash
# One-time server setup. Run as root: sudo ./scripts/server-setup.sh
set -euo pipefail

# System logs: at most 200 MB, at most 30 days
mkdir -p /etc/systemd/journald.conf.d
cat > /etc/systemd/journald.conf.d/size.conf <<'EOF'
[Journal]
SystemMaxUse=200M
MaxRetentionSec=30day
EOF
systemctl restart systemd-journald
journalctl --rotate
journalctl --vacuum-size=200M --vacuum-time=30d
