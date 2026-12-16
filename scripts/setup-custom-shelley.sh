#!/usr/bin/env bash
# Provision a new exe.dev VM with the customized Shelley from a fork.
#
# Runs at first boot as /exe.dev/setup (see
# https://exe.dev/docs/customization.md): clone the fork into the canonical
# customization checkout, add the upstream remote, check out custom, build a
# customized binary (make build-custom) and install it over the stock Shelley.
#
# Apply to one new VM:
#   curl -fsSL https://raw.githubusercontent.com/pacificrouting/shelley/custom/scripts/setup-custom-shelley.sh \
#     | ssh exe.dev new --name my-vm --setup-script /dev/stdin
# Or make it the default for every VM you create:
#   curl -fsSL https://raw.githubusercontent.com/pacificrouting/shelley/custom/scripts/setup-custom-shelley.sh \
#     | ssh exe.dev defaults write dev.exe new.setup-script
set -euxo pipefail

FORK=https://github.com/pacificrouting/shelley
UPSTREAM=https://github.com/boldsoftware/shelley
dir="$HOME/.config/shelley/shelley-customization"

if [ ! -d "$dir/.git" ]; then
	mkdir -p "$(dirname "$dir")"
	git clone "$FORK" "$dir"
	cd "$dir"
	git remote add upstream "$UPSTREAM" 2>/dev/null || true
	git fetch upstream main --tags
	git checkout -B custom origin/custom
fi

cd "$dir"
git fetch origin custom --tags
git fetch upstream main --tags
git checkout custom
git reset --hard origin/custom

make build-custom

# Daily unattended rebase-and-install when a new mainline release lands.
scripts/install-auto-upgrade-timer || echo "WARNING: auto-upgrade timer was not installed" >&2

# Side-by-side install over the running binary (a running binary cannot be
# overwritten in place), then restart Shelley.
sudo -n cp bin/shelley /usr/local/bin/shelley.new
sudo -n mv /usr/local/bin/shelley.new /usr/local/bin/shelley
sudo -n systemctl restart shelley.service || true
