# Vilox Lab

[Vilox](https://github.com/vilox-io/vilox) runs the same tests on Android,
iOS and HarmonyOS. This repository contains the three native Lab apps, a
local test server and the acceptance suite. It also builds the small offline
example used for first-run onboarding.

- **Studio example** — One offline case checks the nickname field on a
  simulator. The workspace contains a simulator app, its config and
  `cases/first-run.vilox.ts`. It runs without the Lab backend or capture CA.
- **Source Lab** — This repository contains **65 cases** across 13 files
  (57 main cases and 8 in `tests/acceptance/`). One check in
  `tests/components.vilox.ts` uses a vision model to compare two screenshots.

## Package and publish the offline example

Vilox Lab releases its offline example independently from Vilox. The release
version, tag, build, and GitHub workflow in this repository do not use the
Vilox runtime checkout, product version, product tags, or release runner.

`package-example.py` builds the three simulator apps first. Use
`--skip-build` to package current local simulator artifacts after verifying
their origin. From the resulting directory, `release-example.py` produces
one self-contained archive per requested simulator platform.
An archive contains only that platform's Lab
app, the case, `example.json`, and a `vilox.config.ts` limited to that
platform. The signed iPhone IPA belongs to source runs only.

```sh
python3 package-example.py --output /path/to/lab-example
python3 release-example.py package \
  --example /path/to/lab-example \
  --version 0.1.0 \
  --output /path/to/vilox-lab-example-0.1.0
```

Omit `--platform` to package all three platforms in one release directory.
Repeat `--platform` to select several platforms, or pass one platform for an
independent archive:

```sh
python3 release-example.py package \
  --example /path/to/lab-example \
  --version 0.1.0 \
  --platform android \
  --output /path/to/vilox-lab-example-0.1.0-android
```

Each release directory contains:

- `vilox-lab-example-VERSION-PLATFORM.tar.gz` for each selected platform.
- `release.json`, with the independent version, `lab-vVERSION` tag, platform,
  app ID, workspace paths, archive size, and SHA-256 digest.
- `SHA256SUMS`, covering `release.json` and every platform archive.

Verify a local or downloaded release directory, including metadata, checksums,
archive contents, single-platform configuration, and app identity. Checking
an Android archive requires `aapt2` from Android SDK Build Tools 36.0.0
under `ANDROID_HOME`. The build step also checks the APK signature with
`apksigner` and verifies the ad hoc simulator app signature with `codesign`.

```sh
python3 release-example.py verify \
  --release /path/to/vilox-lab-example-0.1.0 --version 0.1.0 --platform all
python3 release-example.py verify \
  --release /path/to/vilox-lab-example-0.1.0-android --version 0.1.0 --platform android
```

You can also check the downloaded files directly with the standard checksum
tool and extract one platform workspace:

```sh
cd /path/to/vilox-lab-example-0.1.0
shasum -a 256 -c SHA256SUMS
tar -xzf vilox-lab-example-0.1.0-android.tar.gz
```

Publishing uses the GitHub CLI and the repository's own GitHub Releases. The
target repository defaults to the checkout's `origin`. Pass
`--repository OWNER/REPOSITORY` to override it. Use `--draft` to upload a
draft, or omit it to publish directly:

```sh
python3 release-example.py publish \
  --release /path/to/vilox-lab-example-0.1.0 \
  --draft
python3 release-example.py publish \
  --release /path/to/vilox-lab-example-0.1.0
```

Pass `--dry-run` to run the same verification and print the target without
creating a GitHub Release.

The `Lab Release` GitHub Actions workflow runs on `ubuntu-latest` and does not
build apps or require a self-hosted runner. After a local `--draft` upload,
manually dispatch it with the `lab-vVERSION` tag and `publish: true` to download
the draft assets, rerun `verify`, and publish the draft. Dispatch it with
`publish: false` to check an existing release without changing it.

### Check the first run against a candidate

Use the [author checks](#checks) on each reviewed, extracted platform
workspace. On a fresh Studio install, select one simulator and record the
installed `exampleVersion`. Run the nickname case twice with the Lab server
stopped. Add a second platform to the same managed workspace and check the
version and nickname result again. Record installation and each run separately.

The first install defaults to the latest Lab release. For a pinned pair,
use `vilox lab install --json '{"platforms":["android"],"version":"0.1.0"}'`
with the reviewed example version. Adding a platform without a version uses
the installed release. Selecting a different version updates all installed
platforms together, so that release must include them all. Check the existing
workspace after the upgrade. For a breaking author API change, migrate the
Lab sources, example, Worker and Engine together.

## Run cases

Clone the repository and run the commands from its root.

```sh
git clone https://github.com/vilox-io/vilox-lab.git
cd vilox-lab
```

On an Apple
silicon Mac, use the `vilox` CLI from your [release](https://github.com/vilox-io/vilox/blob/main/README.md#install) or
[candidate](https://github.com/vilox-io/vilox/blob/main/CONTRIBUTING.md#verify-device-behavior), Python 3.12+ and Go 1.26
for the local backend. Prepare only the tools for your target.

| Target | Tools for the Lab app and device |
| --- | --- |
| Android 8+ (API 26) | JDK 17, `gradle` 8.13 on `PATH`, Android SDK (`ANDROID_HOME`) with Platform 36, Build Tools 36.0.0 and Platform Tools (`adb`). For automatic CA installation, choose an emulator image that supports `adb root`. |
| iOS 16+ | Xcode with Swift 6.1+, `xcodegen` on `PATH` and an iOS Simulator runtime for simulator runs |
| HarmonyOS API 20+ | DevEco Studio, HarmonyOS SDK 26 and `hdc`. Set `OHOS_BASE_SDK_HOME` for a custom SDK location. |

### Register this Lab directory

Start one simulator or emulator, or connect a phone. If you ran the packaged
Android example, create and start a fresh emulator in **Android Studio → Device Manager**.
Use its `deviceId` throughout. Both APKs use `dev.vilox.lab`, so different CI
and local debug keys can cause `INSTALL_FAILED_UPDATE_INCOMPATIBLE`.

Register this checkout once as a dedicated **Vilox Lab** workspace with
`appId` set to `lab`. `run.py` checks this exact root. The managed **Lab**
example lives in a separate directory.
`apps` selects the app IDs, [vilox.config.ts](vilox.config.ts) supplies build
paths and `backendOrigins` allows the local control endpoint.
The public fixture CA lives at `~/.vilox/lab/tls/ca.pem` by default.
To keep using a custom TLS directory, export `VILOX_LAB_TLS_DIR` with its
absolute path before registration and each run. Keep that directory outside
temporary release stages. The server creates the CA at first startup.

```sh
vilox workspace create --json "$(python3 -c '
import json, os
from run import workspace_network
print(json.dumps({
    "root": os.getcwd(), "name": "Vilox Lab", "appId": "lab",
    "apps": {
        "android": "dev.vilox.lab", "harmony": "dev.vilox.lab",
        "ios:simulator": "dev.vilox.lab", "ios:physical": "dev.vilox.lab"
    },
    **workspace_network()
}))
')"
vilox device list
```

Replace `WORKSPACE_ID` and `DEVICE_ID` below with `workspaceId` and `deviceId`
from these commands. For an existing workspace, use `vilox workspace list` to
check the exact `root`, `appId`, `backendOrigins`, `captureHosts` and
`networkEnvironment`. Print the expected network fields as JSON.

```sh
python3 -c 'import json; from run import workspace_network; print(json.dumps(workspace_network(), indent=2))'
```

For a dedicated workspace that still points to an old stage, set
`VILOX_LAB_TLS_DIR` to its persistent TLS directory or choose a stable directory
and update the upstream CA path once with `vilox --workspace WORKSPACE_ID env set
--upstream-cas '["/absolute/path/to/tls/ca.pem"]'`. If registering a previously
unconfigured source checkout, apply the displayed `networkEnvironment` via
`workspace update --environment` and `captureHosts` via `env hosts --hosts`
only in that dedicated workspace. Setting the environment replaces any
selected plugin environment. To fix `WORKSPACE_APP_NOT_DECLARED`,
use `vilox --workspace WORKSPACE_ID workspace update --apps 'APP_MAP'`,
replacing `APP_MAP` with the complete `apps` object above.

### Configure the vision model

For the full suite, select your **Vilox Lab** workspace in Studio. Under
**Settings → Model**, add a connection that supports images and choose
**Set as vision model** from its menu. Check `bindings.vision` with
`vilox --workspace WORKSPACE_ID model get` if the comparison reports
`MODEL_CAPABILITY_NOT_CONFIGURED`.

To bind an existing connection from the CLI, use the `connectionId` from
`model get` with `vilox --workspace WORKSPACE_ID model set --bind-vision CONNECTION_ID`.

### Prepare the device and capture CA

For a phone, check the [signing steps](#physical-devices) first.
Prepare each target again after changing the Runtime or losing its session.

On a new HarmonyOS emulator, open **Settings → WLAN**. Select the built-in
virtual network (for example, `VirtWifi` on HarmonyOS 6.1.1) and wait for
**Connected**. **Open** describes the network's security. Capture needs an
active connection and reports `HARMONY_WLAN_CONNECTED_ROW_NOT_FOUND` if it
cannot find one.

On each new simulator, install the Vilox CA once before preparing the device.
This avoids restarting Android instrumentation when `adb root` restarts
the emulator's ADB daemon.

```sh
vilox --workspace WORKSPACE_ID capture ca --device-id DEVICE_ID
vilox device list
vilox --workspace WORKSPACE_ID device prepare --device-id DEVICE_ID
```

Check for `{"ok":true}`. If `ok` is false, read `reason` before continuing.
Check `ca.status` in the device list. `needs_setup` blocks capture. With
`unknown`, verify [trust on the device](https://github.com/vilox-io/vilox/blob/main/docs/capture-and-mock.md#ca).

On a physical phone, prepare after signing, run `capture ca`, then trust the
certificate manually in the platform settings.

### iOS software keyboard visibility

Only cases that assert `keyboardVisible` need this setup. Ordinary UI
interaction does not. In Xcode 27, open **Device Hub → Device → Keyboard** and
turn off **Simulate Hardware Keyboard**. When an input is focused, use
**Toggle Software Keyboard** as needed.

### Run one file on one device

```sh
lab_output="$(mktemp -d)/run.json"
python3 run.py --workspace WORKSPACE_ID --device DEVICE_ID \
  --case tests/network-variants.vilox.ts --output "$lab_output"
```

Use a new output path in an existing directory for each run. `run.py` checks
the dedicated network settings, builds the selected apps and starts the
[backend](server/README.md) on `127.0.0.1:8787`. It checks the live workspace
again before submission and stops its backend on completion or interruption.
`--state` selects the backend build directory. The CA directory, host mapping
and capture target stay bound to the dedicated workspace across stages.
The Engine checks each declared app once per device batch. Lab builds stamp
a fresh version code on every platform. An installed copy may be replaced
even when its displayed version matches. Repeat `--device` and `--case` in one invocation to share the backend.
Case paths are relative to this repository root.

### Run all cases on three simulators

From the repository root, run all 13 files in one invocation to share the backend.
In Bash or Zsh, this selects 65 cases per simulator for 195 cells in total.

```bash
lab_output="$(mktemp -d)/run.json"
cases=()
for file in tests/acceptance/*.vilox.ts tests/*.vilox.ts
do
  cases+=(--case "$file")
done
python3 run.py --workspace WORKSPACE_ID \
  --device ANDROID_SIM_DEVICE_ID \
  --device HARMONY_SIM_DEVICE_ID \
  --device IOS_SIM_DEVICE_ID \
  "${cases[@]}" --output "$lab_output"
```

The runner prints the `vilox run start --wait` response and saves it to
`$lab_output`. It exits zero only when the result status and aggregate matrix
are `passed`, evidence is complete, and `cleanupErrors` is empty. Use
`result.runId` as `RUN_ID`.

```sh
vilox --workspace WORKSPACE_ID run get --run-id RUN_ID
vilox version
```

`result.cells` contains one row per attempt. Each attempt lives at
`runs/RUN_ID/CASE_ID/DEVICE_ID/attempts/NNN/`, with screenshots, interface
trees, attachments, `steps.jsonl`, and `flows.jsonl`. Each device batch
uses one log stream. Check `device-log-status.json` for `recorded`, `empty`,
`unsupported`, or `failed` and an optional diagnostic code. Completed logs
are stored as `device.log` or `device.log.gz`. Studio reads both directly.
`blocked`, `unstable`, and `interrupted` are terminal failure results.
`evidenceIncomplete` and any `cleanupErrors` item prevent acceptance even when
the case verdict passed. Each cleanup item is
`{deviceId, resource, code}`, where resource is `app`, `webview`, `session`, or `capture`.
Repeated attempts are numbered from `001` without gaps.

Report step timing across all recorded attempts:

```sh
python3 speed.py runs/RUN_ID
```

Report the reviewed Lab commit, platform, device kind, case file, `result.runId`
and outcome. Include `runtime.version` and `runtime.buildId` from `vilox version`.
For release acceptance, pair these with the verified example version and
archive digest, the candidate digest and the exact device roles. Product
`packaging/acceptance.py qualify` checks the reviewed 65 identities and
rejects missing or duplicate cells. A declared version-specific simulator
scope covers 195 cells. The default six roles cover 390 cells.
For a failure include the aggregate verdict, affected attempt, and `reason`.
Include `cleanupErrors` or incomplete-evidence findings when present.
If setup failed before a run started, share the failing command and sanitized
error.

### Physical devices

Connect the phone to a network that can reach the Mac's capture proxy.

- **Android** uses a local signing key for the Vilox device package and Gradle's
  debug key for Lab. Install `Download/vilox-ca.crt` in Settings after `capture ca`.
- **iPhone** needs a [signed Runner](https://github.com/vilox-io/vilox/blob/main/docs/device-signing-setup.md#part-1--ios-physical-device).
  Export `VILOX_IOS_TEAM` for a development team that can sign
  `dev.vilox.lab` for the phone. By default `run.py` generates the Xcode
  project, builds for `iphoneos` with automatic signing and packages the
  [signed IPA](#build-the-demo-apps) for installation.
  Transfer the CA from the returned `file`, install the profile and enable full trust.
- **HarmonyOS** uses [Studio's first install](https://github.com/vilox-io/vilox/blob/main/docs/device-signing-setup.md#first-install-in-studio)
  with the executor project downloaded from Studio for `dev.vilox.mobile`. Select the project's root `build-profile.json5` after configuring signing in DevEco.
  For the Lab HAP, configure [app signing](https://github.com/vilox-io/vilox/blob/main/docs/device-signing-setup.md#signing-an-application-under-test)
  with `harmony.profiles["dev.vilox.lab"]` and its matching certificate and key.

## Build the demo apps

For a manual build, use the command for your target. Pass `--no-build` to
`run.py` only when the declared artifacts are current.

Android's debuggable Lab APK trusts the user CA store and enables WebView inspection.

```sh
gradle -p app/android :app:assembleWebviewAcceptance --no-daemon
```

For iOS Simulator, generate the project and build the app.

```sh
xcodegen generate --spec app/ios/project.yml
xcodebuild -project app/ios/ViloxLab.xcodeproj -scheme ViloxLab \
  -sdk iphonesimulator -destination 'generic/platform=iOS Simulator' \
  -derivedDataPath .checks/ios CODE_SIGN_IDENTITY=- DEVELOPMENT_TEAM= build
```

For a physical iPhone or iPad, the fixture must be a signed device build,
because Vilox cover-installs the declared artifact to keep the App fresh.
Set `VILOX_IOS_TEAM` before invoking `run.py`. For a manual build using
the same team, generate both the signed app and its IPA.

```sh
xcodegen generate --spec app/ios/project.yml
xcodebuild -project app/ios/ViloxLab.xcodeproj -scheme ViloxLab \
  -sdk iphoneos -destination 'generic/platform=iOS' \
  -derivedDataPath .checks/ios-device CODE_SIGN_STYLE=Automatic \
  DEVELOPMENT_TEAM="${VILOX_IOS_TEAM:?}" -allowProvisioningUpdates build
python3 -c '
from pathlib import Path
from lab_artifacts import ARTIFACTS
from run import package_ipa
ipa = Path(ARTIFACTS["ios"]["physical"])
package_ipa(ipa.with_suffix(".app"), ipa)
'
```

Use `--no-build` only after verifying the current
`.checks/ios-device/Build/Products/Debug-iphoneos/ViloxLab.ipa` contains
`Payload/ViloxLab.app/Info.plist` and a valid signed app for that device.

For HarmonyOS, use `--sdk` to override SDK discovery here or `--harmony-sdk`
when running `run.py`.

```sh
python3 app/harmony/build.py
```

## Checks

These checks run without a device. Choose the one for your change.

- Backend (Go 1.26) — `go -C server test ./...`
- iOS gRPC (Python, Swift, Node and OpenSSL) — `python3 app/ios/tests/check-grpc.py`
- TypeScript cases (npm and the packaged Worker) — set `VILOX_RUNTIME` to the
  directory containing `manifest.json`, `worker/` and `node/`. Find the active
  manifest in `~/Library/Application Support/dev.vilox.runtime/active.json`.

```sh
npm ci --prefix tests
"$VILOX_RUNTIME/node/bin/node" check.mjs "$VILOX_RUNTIME"
```

To check a reviewed first-run archive with the same candidate Worker, pass
the directory extracted from the verified tarball. Run this from the Lab
checkout. Type checking covers the source root config, example sources and
extracted config and script. The Worker collects the offline case separately from
the 65 source cases. The Worker loads the supplied TypeScript during collection.

```sh
"$VILOX_RUNTIME/node/bin/node" check.mjs "$VILOX_RUNTIME" \
  --example /path/to/extracted/vilox-lab-example-0.1.0-android
```

## Capture on devices

Lab apps use the system proxy and trust store. Android uses the global proxy
and `adb reverse` on emulators. If a phone ignores the global proxy, use
`proxy.address` from `vilox device list` in its Wi-Fi settings. iOS Simulator
temporarily uses the Mac's system proxy. Vilox drives Wi-Fi settings on iPhone
and HarmonyOS, with `hdc rport` for HarmonyOS emulators.

See [capture details](https://github.com/vilox-io/vilox/blob/main/docs/capture-and-mock.md) and the
[Lab coverage matrix](COVERAGE.md) for the evidence each scenario checks.

## License

MIT Non-Commercial License, free for non-commercial use only. Commercial
use requires a separate written license from the copyright holder. See
[LICENSE](LICENSE).
