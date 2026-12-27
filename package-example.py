#!/usr/bin/env python3
"""Package the offline Lab workspace for Android, iOS and HarmonyOS simulators."""

import argparse
import json
import os
from pathlib import Path
import plistlib
import re
import shutil
import subprocess
import tempfile
import zipfile

from lab_artifacts import (EXAMPLE_CASE, PLATFORM_ARTIFACTS, SIMULATOR_ARTIFACTS,
                           android_tools, check_android_package, render_config)
from run import build_fixtures


LAB = Path(__file__).resolve().parent
APP_ID = "dev.vilox.lab"


def verify_android(apk):
    version_code, debuggable = check_android_package(apk, APP_ID)
    if not re.fullmatch(r"[1-9][0-9]*", version_code or "") or not debuggable:
        raise ValueError("Expected the debuggable Lab webviewAcceptance APK with a positive versionCode")
    subprocess.run([android_tools() / "apksigner", "verify", apk], check=True)


def verify_harmony(hap):
    if b"<hap sign block>" in hap.read_bytes():
        raise ValueError("Expected an unsigned Lab simulator HAP")
    with zipfile.ZipFile(hap) as archive:
        manifest = json.loads(archive.read("module.json"))
        package = json.loads(archive.read("pack.info"))["summary"]["app"]
        corrupt = archive.testzip()
        if corrupt:
            raise ValueError(f"Corrupt HAP entry {corrupt}")
    app = manifest["app"]
    module = manifest["module"]
    if (app["bundleName"] != APP_ID or package["bundleName"] != APP_ID
            or app["versionCode"] < 1 or app["versionCode"] != package["version"]["code"]
            or module["name"] != "entry" or module["mainElement"] != "EntryAbility"):
        raise ValueError("Invalid Lab HAP identity, versionCode or entry ability")


def verify_ios(bundle):
    info = plistlib.loads((bundle / "Info.plist").read_bytes())
    if (info["CFBundleIdentifier"] != APP_ID or not info["CFBundleVersion"]
            or info["CFBundleSupportedPlatforms"] != ["iPhoneSimulator"]
            or (bundle / "embedded.mobileprovision").exists()):
        raise ValueError("Expected a versioned Lab simulator app without a provisioning profile")
    executable = bundle / info["CFBundleExecutable"]
    if not executable.is_file() or not os.access(executable, os.X_OK):
        raise ValueError(f"Missing or non-executable iOS app binary {executable}")
    subprocess.run(["codesign", "--verify", "--deep", "--strict", bundle], check=True)
    signature = subprocess.check_output(["codesign", "-dv", bundle], stderr=subprocess.STDOUT, text=True)
    if "Signature=adhoc" not in signature.splitlines():
        raise ValueError("Expected ad hoc signing for the Lab simulator app")


def package(workspace):
    (workspace / "apps").mkdir(parents=True)
    verifiers = {"android": verify_android, "ios": verify_ios, "harmony": verify_harmony}
    for platform, source in SIMULATOR_ARTIFACTS.items():
        artifact = workspace / PLATFORM_ARTIFACTS[platform]
        if platform == "ios":
            shutil.copytree(LAB / source, artifact)
        else:
            shutil.copy2(LAB / source, artifact)
        verifiers[platform](artifact)

    (workspace / EXAMPLE_CASE).parent.mkdir()
    shutil.copyfile(LAB / "example/first-run.ts", workspace / EXAMPLE_CASE)
    config = render_config(SIMULATOR_ARTIFACTS, APP_ID)
    (workspace / "vilox.config.ts").write_text(config, encoding="utf-8")
    manifest = {"name": "Lab", "case": EXAMPLE_CASE, "apps": dict.fromkeys(SIMULATOR_ARTIFACTS, APP_ID)}
    (workspace / "example.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, required=True, help="New or empty workspace directory")
    parser.add_argument("--skip-build", action="store_true", help="Reuse existing local simulator builds")
    parser.set_defaults(harmony_sdk=None)
    args = parser.parse_args()
    output = args.output.resolve()
    if output.exists() and (not output.is_dir() or any(output.iterdir())):
        parser.error("--output must be a new or empty directory")
    if not args.skip_build:
        targets = [{"platform": platform, "kind": "simulator"} for platform in SIMULATOR_ARTIFACTS]
        build_fixtures(args, LAB, targets)
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=output.parent) as staging:
        workspace = Path(staging) / "Lab"
        package(workspace)
        workspace.rename(output)


if __name__ == "__main__":
    try:
        main()
    except (OSError, RuntimeError, ValueError, subprocess.CalledProcessError, zipfile.BadZipFile) as error:
        raise SystemExit(str(error)) from error
