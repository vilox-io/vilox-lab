"""Build outputs and the simulator-only projection used by both example tools."""

import os
from pathlib import Path
import re
import subprocess


ANDROID_APK = "app/android/app/build/outputs/apk/webviewAcceptance/app-webviewAcceptance.apk"
HARMONY_HAP = "app/harmony/entry/build/default/outputs/default/entry-default-unsigned.hap"
ARTIFACTS = {
    "android": {"simulator": ANDROID_APK, "physical": ANDROID_APK},
    "ios": {
        "simulator": ".checks/ios/Build/Products/Debug-iphonesimulator/ViloxLab.app",
        "physical": ".checks/ios-device/Build/Products/Debug-iphoneos/ViloxLab.ipa",
    },
    "harmony": {"simulator": HARMONY_HAP, "physical": HARMONY_HAP},
}
SIMULATOR_ARTIFACTS = {
    platform: kinds["simulator"] for platform, kinds in ARTIFACTS.items() if "simulator" in kinds
}
PLATFORM_ARTIFACTS = {
    platform: f"apps/{Path(source).name}" for platform, source in SIMULATOR_ARTIFACTS.items()
}
EXAMPLE_CASE = "cases/first-run.vilox.ts"


def android_tools():
    sdk = Path(os.environ.get("ANDROID_HOME", Path.home() / "Android/sdk"))
    return sdk / "build-tools/36.0.0"


def check_android_package(apk, app_id):
    badging = subprocess.check_output([android_tools() / "aapt2", "dump", "badging", apk], text=True)
    package = re.search(r"^package: name='([^']+)'(?: versionCode='([^']*)')?", badging, re.MULTILINE)
    if not package or package[1] != app_id:
        raise ValueError(f"Android APK package name differs from {app_id}")
    return package[2], "application-debuggable" in badging.splitlines()


def render_config(platforms, app_id):
    blocks = []
    for platform in platforms:
        artifact = f"artifact: {{ simulator: '{PLATFORM_ARTIFACTS[platform]}' }}"
        if platform == "harmony":
            blocks.append(
                "    harmony: {\n"
                "      id,\n"
                "      abilityName: 'EntryAbility',\n"
                "      launchType: 'singleton',\n"
                f"      {artifact},\n"
                "    },"
            )
        else:
            blocks.append(f"    {platform}: {{ id, {artifact} }},")
    applications = "\n".join(blocks)
    return (
        "import { defineConfig } from '@vilox/test';\n\n"
        f"const id = '{app_id}';\n\n"
        "export default defineConfig({\n"
        "  app: {\n"
        f"{applications}\n"
        "  },\n"
        "});\n"
    )
