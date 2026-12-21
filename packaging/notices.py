"""Collect license texts for dependencies actually linked into the two binaries."""
import os
import pathlib
import subprocess
import sys

def go(*args, env=None):
    return subprocess.check_output(["go", *args], env=env, text=True).strip()

notices = {"Go standard library": pathlib.Path(go("env", "GOROOT")) / "LICENSE"}
for target, arch, cgo in [("darwin", "arm64", "1"), ("windows", "amd64", "0")]:
    env = dict(os.environ, GOOS=target, GOARCH=arch, CGO_ENABLED=cgo)
    fmt = "{{if .Module}}{{if not .Module.Main}}{{.Module.Path}} {{.Module.Version}}|{{.Module.Dir}}{{end}}{{end}}"
    for line in go("list", "-deps", "-f", fmt, ".", env=env).splitlines():
        if not line:
            continue
        module, base = line.split("|", 1)
        notices[module] = pathlib.Path(base) / "LICENSE"
with open(sys.argv[1], "w", encoding="utf-8") as dst:
    for name, license_path in sorted(notices.items()):
        dst.write(name + "\n" + "=" * len(name) + "\n\n")
        dst.write(license_path.read_text(encoding="utf-8").rstrip() + "\n\n")
