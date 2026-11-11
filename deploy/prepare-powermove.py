#!/usr/bin/env python3
"""Run as the Podman owner through podman unshare before starting Vikunja."""
import os
import stat

DIRECTORY = '/tmp/vikunja-powermove-rafael'
RUNTIME_UID = 1000
RUNTIME_GID = 1000

try:
    os.mkdir(DIRECTORY, 0o700)
    created = True
except FileExistsError:
    created = False

fd = os.open(DIRECTORY, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
try:
    if created:
        os.fchown(fd, RUNTIME_UID, RUNTIME_GID)
    info = os.fstat(fd)
    if info.st_uid != RUNTIME_UID or info.st_gid != RUNTIME_GID or stat.S_IMODE(info.st_mode) != 0o700:
        raise SystemExit('Powermove temporary directory has unexpected ownership or permissions')
finally:
    os.close(fd)
