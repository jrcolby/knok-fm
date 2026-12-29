#!/bin/bash
# Frees disk space used by old Docker builds. Runs after each deploy and weekly
# from cron. Never touches volumes (the database) or images that are in use.
set -euo pipefail

# Untagged images left behind by old builds. The last release is tagged :previous
# by deploy.sh, so it stays available for rollback.
docker image prune -f | tail -1

# Build cache not used in the last week
docker builder prune -f --filter until=168h | tail -1

df -h / | awk 'NR == 2 { print "Disk: " $5 " used, " $4 " free" }'
