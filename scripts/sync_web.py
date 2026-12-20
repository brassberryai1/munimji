#!/usr/bin/env python3
"""Keep phone/ and pages/ strictly identical to root canonical PWA assets."""
import hashlib
import os
import shutil
import sys

WEB_FILES = [
    "index.html", "data.js", "drive.js", "sw.js", "manifest.webmanifest",
    "icon-192.png", "icon-512.png", "cover.jpg", "splash-fill.png", "splash-track.png",
]

def sha256(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()

def main():
    check_only = "--check" in sys.argv
    drift = []
    for wf in WEB_FILES:
        if not os.path.exists(wf):
            drift.append(f"MISSING root/{wf}")
            continue
        src_h = sha256(wf)
        for target in ("phone", "pages"):
            dst = os.path.join(target, wf)
            if check_only:
                if not os.path.exists(dst) or sha256(dst) != src_h:
                    drift.append(f"DRIFT {dst} != {wf}")
            else:
                os.makedirs(target, exist_ok=True)
                shutil.copy2(wf, dst)
    if drift:
        print("\n".join(drift))
        sys.exit(1)
    print("OK: phone/ and pages/ match root canonical web assets.")

if __name__ == "__main__":
    main()
