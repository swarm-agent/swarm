#!/bin/sh
# The installer of the old Swarm (up to v0.1.59) was here. Its command and its updates may still
# ask for this address, often as root. So this only says where the new one is, and ends with 1.
cat >&2 <<'END'
This address belonged to the old Swarm. Nothing was changed.

The new Swarm is installed without sudo, on Ubuntu 24.04 with x86-64:

  wget -qO- https://raw.githubusercontent.com/swarm-agent/swarm/main/install.sh | sh

An old Swarm that is on this computer goes on, but gets no updates any more. To remove it:

  wget -qO- https://raw.githubusercontent.com/swarm-agent/swarm/v0.1.59/containers/headless/app/install.sh | sudo bash -s -- uninstall
END
exit 1
