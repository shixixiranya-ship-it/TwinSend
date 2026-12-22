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
        license_path = pathlib.Path(base) / "LICENSE"
        if module.startswith("github.com/wailsapp/go-webview2 "):
            notices[module + " / WebView loader"] = pathlib.Path(base) / "webviewloader" / "LICENSE"
        notices[module] = license_path if license_path.exists() else license_path.with_suffix(".md")
with open(sys.argv[1], "w", encoding="utf-8") as dst:
    for name, license_path in sorted(notices.items()):
        dst.write(name + "\n" + "=" * len(name) + "\n\n")
        dst.write(license_path.read_text(encoding="utf-8").rstrip() + "\n\n")
