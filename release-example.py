#!/usr/bin/env python3
"""Package, verify, and publish standalone Vilox Lab offline example releases."""

import argparse
import gzip
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import plistlib
import re
import shutil
import stat
import subprocess
import tarfile
import tempfile
import zipfile


ROOT = Path(__file__).resolve().parent
PLATFORMS = ("android", "ios", "harmony")
PLATFORM_ARTIFACTS = {
    "android": "apps/app-webviewAcceptance.apk",
    "ios": "apps/ViloxLab.app",
    "harmony": "apps/entry-default-unsigned.hap",
}
SCHEMA_VERSION = 1
SEMVER = re.compile(
    r"^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)"
    r"(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$"
)
SHA256 = re.compile(r"^[0-9a-f]{64}$")
APP_ID = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]*$")
REPOSITORY = re.compile(r"^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$")


def fail(message):
    raise ValueError(message)


def validate_version(version):
    if not isinstance(version, str) or not SEMVER.fullmatch(version):
        fail("Lab release version must be semantic versioning (for example 0.1.0)")
    return version


def release_tag(version):
    return "lab-v" + validate_version(version)


def archive_root(version, platform):
    return f"vilox-lab-example-{validate_version(version)}-{platform}"


def archive_name(version, platform):
    return archive_root(version, platform) + ".tar.gz"


def normalize_platforms(values, *, default_all):
    if not values:
        return list(PLATFORMS) if default_all else None
    if "all" in values:
        if len(set(values)) != 1:
            fail("--platform all cannot be combined with a specific platform")
        return list(PLATFORMS)
    unknown = sorted(set(values) - set(PLATFORMS))
    if unknown:
        fail("Unsupported platform: " + ", ".join(unknown))
    return [platform for platform in PLATFORMS if platform in set(values)]


def safe_relative(value, label):
    if not isinstance(value, str) or not value or "\\" in value or "\0" in value:
        fail(f"{label} must be a non-empty relative POSIX path")
    path = PurePosixPath(value)
    if path.is_absolute() or any(part in ("", ".", "..") for part in path.parts) or not path.parts:
        fail(f"{label} must stay inside its workspace")
    return path


def validate_app_id(app_id):
    if (not isinstance(app_id, str) or not APP_ID.fullmatch(app_id)
            or ".." in app_id or len(app_id) > 255):
        fail(f"Invalid application ID: {app_id!r}")
    return app_id


def sha256_file(path):
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def checked_child(root, parts, label):
    current = root
    for part in parts:
        current = current / part
        if current.is_symlink():
            fail(f"{label} must not contain symlinks: {current}")
    return current


def reject_symlinks(root):
    root_stat = root.lstat()
    if stat.S_ISLNK(root_stat.st_mode) or not stat.S_ISDIR(root_stat.st_mode):
        fail(f"Expected an ordinary directory: {root}")
    for directory, directories, files in os.walk(root, followlinks=False):
        for name in directories + files:
            path = Path(directory) / name
            mode = path.lstat().st_mode
            if stat.S_ISLNK(mode):
                fail(f"Unsupported symbolic link in offline example: {path}")
            if not (stat.S_ISDIR(mode) or stat.S_ISREG(mode)):
                fail(f"Unsupported file type in offline example: {path}")


def validate_artifact(root, platform, app_id):
    relative = PurePosixPath(PLATFORM_ARTIFACTS[platform])
    artifact = checked_child(root, relative.parts, f"{platform} artifact")
    if platform == "android":
        if not artifact.is_file() or artifact.stat().st_size == 0:
            fail(f"Missing Android APK: {artifact}")
        try:
            with zipfile.ZipFile(artifact) as archive:
                corrupt = archive.testzip()
                if corrupt:
                    fail(f"Corrupt Android APK entry: {corrupt}")
                if "AndroidManifest.xml" not in archive.namelist():
                    fail("Android APK has no AndroidManifest.xml")
        except zipfile.BadZipFile as error:
            raise ValueError(f"Invalid Android APK: {artifact}") from error
        return
    if platform == "harmony":
        if not artifact.is_file() or artifact.stat().st_size == 0:
            fail(f"Missing HarmonyOS HAP: {artifact}")
        if b"<hap sign block>" in artifact.read_bytes():
            fail("Expected an unsigned HarmonyOS simulator HAP")
        try:
            with zipfile.ZipFile(artifact) as archive:
                corrupt = archive.testzip()
                if corrupt:
                    fail(f"Corrupt HarmonyOS HAP entry: {corrupt}")
                module = json.loads(archive.read("module.json"))
                package = json.loads(archive.read("pack.info"))["summary"]["app"]
        except (KeyError, json.JSONDecodeError, zipfile.BadZipFile) as error:
            raise ValueError(f"Invalid HarmonyOS HAP: {artifact}") from error
        app = module.get("app") if isinstance(module, dict) else None
        entry = module.get("module") if isinstance(module, dict) else None
        package_version = package.get("version") if isinstance(package, dict) else None
        if (not isinstance(app, dict) or not isinstance(entry, dict)
                or not isinstance(package, dict) or not isinstance(package_version, dict)):
            fail("HarmonyOS HAP has no module manifest")
        version_code = app.get("versionCode")
        if (app.get("bundleName") != app_id or package.get("bundleName") != app_id
                or not isinstance(version_code, int) or isinstance(version_code, bool) or version_code < 1
                or package_version.get("code") != version_code
                or entry.get("name") != "entry" or entry.get("mainElement") != "EntryAbility"):
            fail("Invalid Lab HAP identity, versionCode, or entry ability")
        return
    if not artifact.is_dir():
        fail(f"Missing iOS simulator app bundle: {artifact}")
    reject_symlinks(artifact)
    info_path = artifact / "Info.plist"
    if info_path.is_symlink() or not info_path.is_file():
        fail("iOS app bundle has no Info.plist")
    try:
        info = plistlib.loads(info_path.read_bytes())
    except Exception as error:
        raise ValueError("Invalid iOS Info.plist") from error
    if not isinstance(info, dict) or info.get("CFBundleIdentifier") != app_id:
        fail("iOS app bundle identifier differs from example.json")
    build_version = info.get("CFBundleVersion")
    if (not isinstance(build_version, str) or not build_version.strip()
            or "$(" in build_version
            or info.get("CFBundleSupportedPlatforms") != ["iPhoneSimulator"]
            or (artifact / "embedded.mobileprovision").exists()):
        fail("Expected a versioned, ad hoc signed iOS simulator app without a provisioning profile")
    executable_name = info.get("CFBundleExecutable")
    if (not isinstance(executable_name, str) or not executable_name
            or "/" in executable_name or "\\" in executable_name):
        fail("Invalid iOS executable name")
    executable = artifact / executable_name
    if executable.is_symlink() or not executable.is_file() or not (executable.stat().st_mode & 0o111):
        fail("Missing or non-executable iOS app binary")
    if not (artifact / "_CodeSignature" / "CodeResources").is_file():
        fail("iOS simulator app has no ad hoc code signature")


def load_example(example_dir):
    try:
        root = example_dir.expanduser().resolve(strict=True)
    except FileNotFoundError as error:
        raise ValueError(f"Offline example does not exist: {example_dir}") from error
    if not root.is_dir():
        fail(f"Offline example is not a directory: {example_dir}")
    manifest_path = root / "example.json"
    config_path = root / "vilox.config.ts"
    if manifest_path.is_symlink() or not manifest_path.is_file():
        fail("Offline example has no ordinary example.json")
    if config_path.is_symlink() or not config_path.is_file():
        fail("Offline example has no ordinary vilox.config.ts")
    try:
        descriptor = json.loads(manifest_path.read_text(encoding="utf-8"))
    except json.JSONDecodeError as error:
        raise ValueError("example.json is not valid JSON") from error
    if not isinstance(descriptor, dict):
        fail("example.json must contain a JSON object")
    name = descriptor.get("name")
    if not isinstance(name, str) or not name.strip():
        fail("example.json has no workspace name")
    case_relative = safe_relative(descriptor.get("case"), "example.json case")
    if (len(case_relative.parts) < 2 or case_relative.parts[0] != "cases"
            or not case_relative.name.endswith(".vilox.ts")):
        fail("example.json case must be a .vilox.ts file under cases/")
    case_path = checked_child(root, case_relative.parts, "example case")
    if not case_path.is_file():
        fail(f"example.json case does not exist: {case_relative}")
    apps = descriptor.get("apps")
    if not isinstance(apps, dict) or not apps:
        fail("example.json must declare at least one platform application")
    for platform, app_id in apps.items():
        if platform not in PLATFORMS:
            fail(f"Unsupported application platform in example.json: {platform}")
        validate_app_id(app_id)
    return {
        "root": root,
        "name": name.strip(),
        "case": case_relative.as_posix(),
        "apps": apps,
    }


def render_config(platform, app_id):
    validate_app_id(app_id)
    if platform == "android":
        block = f"    android: {{ id, artifact: {{ simulator: '{PLATFORM_ARTIFACTS[platform]}' }} }},"
    elif platform == "ios":
        block = f"    ios: {{ id, artifact: {{ simulator: '{PLATFORM_ARTIFACTS[platform]}' }} }},"
    else:
        block = (
            "    harmony: {\n"
            "      id,\n"
            "      abilityName: 'EntryAbility',\n"
            "      launchType: 'singleton',\n"
            f"      artifact: {{ simulator: '{PLATFORM_ARTIFACTS[platform]}' }},\n"
            "    },"
        )
    return (
        "import { defineConfig } from '@vilox/test';\n\n"
        f"const id = '{app_id}';\n\n"
        "export default defineConfig({\n"
        "  app: {\n"
        f"{block}\n"
        "  },\n"
        "});\n"
    )


def write_workspace(example, platform, version, workspace):
    root = workspace / archive_root(version, platform)
    root.mkdir()
    case_relative = PurePosixPath(example["case"])
    destination_case = root.joinpath(*case_relative.parts)
    destination_case.parent.mkdir(parents=True, exist_ok=True)
    shutil.copy2(example["root"].joinpath(*case_relative.parts), destination_case)
    artifact_relative = PurePosixPath(PLATFORM_ARTIFACTS[platform])
    source_artifact = example["root"].joinpath(*artifact_relative.parts)
    destination_artifact = root.joinpath(*artifact_relative.parts)
    destination_artifact.parent.mkdir(parents=True, exist_ok=True)
    if source_artifact.is_dir():
        shutil.copytree(source_artifact, destination_artifact, symlinks=False, copy_function=shutil.copy2)
    else:
        shutil.copy2(source_artifact, destination_artifact)
    manifest = {
        "name": example["name"],
        "case": example["case"],
        "apps": {platform: example["apps"][platform]},
    }
    (root / "example.json").write_text(
        json.dumps(manifest, indent=2, ensure_ascii=False) + "\n", encoding="utf-8"
    )
    (root / "vilox.config.ts").write_text(
        render_config(platform, example["apps"][platform]), encoding="utf-8"
    )
    return root


def write_archive(workspace, archive_path, root_name):
    entries = [(workspace, root_name)]
    relative_paths = sorted(
        workspace.rglob("*"), key=lambda path: path.relative_to(workspace).as_posix()
    )
    for path in relative_paths:
        entries.append((path, root_name + "/" + path.relative_to(workspace).as_posix()))
    with archive_path.open("wb") as raw:
        with gzip.GzipFile(filename="", mode="wb", fileobj=raw, compresslevel=9, mtime=0) as compressed:
            with tarfile.open(fileobj=compressed, mode="w", format=tarfile.PAX_FORMAT) as archive:
                for path, arcname in entries:
                    mode = path.lstat().st_mode
                    if stat.S_ISLNK(mode) or not (stat.S_ISREG(mode) or stat.S_ISDIR(mode)):
                        fail(f"Unsupported file type in workspace: {path}")
                    info = tarfile.TarInfo(arcname)
                    info.mtime = 0
                    info.uid = 0
                    info.gid = 0
                    info.uname = ""
                    info.gname = ""
                    info.mode = stat.S_IMODE(mode) & 0o777
                    if stat.S_ISDIR(mode):
                        info.type = tarfile.DIRTYPE
                        info.size = 0
                        archive.addfile(info)
                    else:
                        info.type = tarfile.REGTYPE
                        info.size = path.stat().st_size
                        with path.open("rb") as stream:
                            archive.addfile(info, stream)


def package_release(args):
    version = validate_version(args.version)
    platforms = normalize_platforms(args.platform, default_all=True)
    example = load_example(args.example)
    for platform in platforms:
        if platform not in example["apps"]:
            fail(f"Offline example does not declare {platform}")
        validate_artifact(example["root"], platform, example["apps"][platform])
    output = args.output.expanduser()
    if output.is_symlink():
        fail("--output must not be a symbolic link")
    output = output.resolve()
    if output.exists() and (not output.is_dir() or any(output.iterdir())):
        fail("--output must be a new or empty directory")
    output.parent.mkdir(parents=True, exist_ok=True)
    stage = Path(tempfile.mkdtemp(prefix=".vilox-lab-release-", dir=str(output.parent)))
    try:
        with tempfile.TemporaryDirectory(
            prefix=".vilox-lab-workspace-", dir=str(output.parent)
        ) as temporary:
            temporary_path = Path(temporary)
            platform_metadata = {}
            for platform in platforms:
                workspace = write_workspace(example, platform, version, temporary_path)
                name = archive_name(version, platform)
                archive_path = stage / name
                write_archive(workspace, archive_path, archive_root(version, platform))
                platform_metadata[platform] = {
                    "platform": platform,
                    "kind": "simulator",
                    "appId": example["apps"][platform],
                    "workspace": {
                        "name": example["name"],
                        "manifest": "example.json",
                        "config": "vilox.config.ts",
                        "case": example["case"],
                    },
                    "artifact": PLATFORM_ARTIFACTS[platform],
                    "archive": {
                        "name": name,
                        "format": "tar.gz",
                        "root": archive_root(version, platform),
                        "size": archive_path.stat().st_size,
                        "sha256": sha256_file(archive_path),
                    },
                }
        metadata = {
            "schemaVersion": SCHEMA_VERSION,
            "version": version,
            "tag": release_tag(version),
            "platforms": platform_metadata,
        }
        metadata_path = stage / "release.json"
        metadata_path.write_text(
            json.dumps(metadata, indent=2, ensure_ascii=False) + "\n", encoding="utf-8"
        )
        checksummed = [("release.json", metadata_path)]
        for platform in platforms:
            name = platform_metadata[platform]["archive"]["name"]
            checksummed.append((name, stage / name))
        lines = [f"{sha256_file(path)}  {name}\n" for name, path in sorted(checksummed)]
        (stage / "SHA256SUMS").write_text("".join(lines), encoding="ascii")
        if output.exists():
            output.rmdir()
        stage.rename(output)
        stage = None
    finally:
        if stage is not None and stage.exists():
            shutil.rmtree(stage, ignore_errors=True)
    print(json.dumps({
        "version": version,
        "tag": release_tag(version),
        "output": str(output),
        "platforms": {
            platform: {
                "archive": platform_metadata[platform]["archive"]["name"],
                "sha256": platform_metadata[platform]["archive"]["sha256"],
                "size": platform_metadata[platform]["archive"]["size"],
            }
            for platform in platforms
        },
    }, indent=2))


def extract_archive(archive_path, root_name, destination):
    directory_modes = {}
    seen = set()
    with tarfile.open(archive_path, "r:gz") as archive:
        for member in archive.getmembers():
            relative = safe_relative(member.name, "archive member")
            normalized = relative.as_posix()
            if relative.parts[0] != root_name:
                fail(f"Archive member is outside {root_name}: {member.name}")
            if normalized in seen:
                fail(f"Duplicate archive member: {member.name}")
            seen.add(normalized)
            target = destination.joinpath(*relative.parts)
            if member.isdir():
                target.mkdir(parents=True, exist_ok=True)
                directory_modes[target] = stat.S_IMODE(member.mode) & 0o777
            elif member.isfile():
                target.parent.mkdir(parents=True, exist_ok=True)
                if target.exists():
                    fail(f"Archive file collides with another member: {member.name}")
                stream = archive.extractfile(member)
                if stream is None:
                    fail(f"Unable to read archive member: {member.name}")
                with stream, target.open("wb") as output:
                    shutil.copyfileobj(stream, output)
                os.chmod(target, stat.S_IMODE(member.mode) & 0o777)
            else:
                fail(f"Unsupported archive member type: {member.name}")
    root = destination / root_name
    if not root.is_dir():
        fail(f"Archive has no root directory: {root_name}")
    for path in sorted(directory_modes, key=lambda item: len(item.parts), reverse=True):
        os.chmod(path, directory_modes[path])
    return root


def validate_workspace(root, platform, version, entry):
    expected_top = {"example.json", "vilox.config.ts", "apps", "cases"}
    if {entry.name for entry in root.iterdir()} != expected_top:
        fail(f"{platform} archive has unexpected workspace entries")
    manifest_path = root / "example.json"
    config_path = root / "vilox.config.ts"
    if manifest_path.is_symlink() or not manifest_path.is_file():
        fail("Archive has no ordinary example.json")
    if config_path.is_symlink() or not config_path.is_file():
        fail("Archive has no ordinary vilox.config.ts")
    expected_manifest = {
        "name": entry["workspace"]["name"],
        "case": entry["workspace"]["case"],
        "apps": {platform: entry["appId"]},
    }
    if json.loads(manifest_path.read_text(encoding="utf-8")) != expected_manifest:
        fail("Archive example.json differs from release metadata")
    if config_path.read_text(encoding="utf-8") != render_config(platform, entry["appId"]):
        fail("Archive vilox.config.ts differs from its platform")
    case_relative = safe_relative(entry["workspace"]["case"], "workspace case")
    case_path = root.joinpath(*case_relative.parts)
    if case_path.is_symlink() or not case_path.is_file():
        fail("Archive is missing its offline case")
    artifact_relative = PurePosixPath(entry["artifact"])
    if entry["artifact"] != PLATFORM_ARTIFACTS[platform]:
        fail("Archive artifact differs from the Lab platform artifact")
    apps = root / "apps"
    if apps.is_symlink() or not apps.is_dir():
        fail(f"{platform} archive has no apps directory")
    if {path.name for path in apps.iterdir()} != {artifact_relative.name}:
        fail(f"{platform} archive must contain only its own Lab artifact")
    validate_artifact(root, platform, entry["appId"])
    files = set()
    for directory, _, names in os.walk(root):
        for name in names:
            files.add((Path(directory) / name).relative_to(root).as_posix())
    artifact_path = root.joinpath(*artifact_relative.parts)
    if artifact_path.is_dir():
        artifact_files = {
            path for path in files if path.startswith(artifact_relative.as_posix() + "/")
        }
    else:
        artifact_files = {artifact_relative.as_posix()}
    expected_files = {
        "example.json",
        "vilox.config.ts",
        case_relative.as_posix(),
    } | artifact_files
    if files != expected_files:
        fail(f"{platform} archive contains unexpected files")


def parse_checksums(path):
    if path.is_symlink() or not path.is_file():
        fail("Release has no ordinary SHA256SUMS")
    entries = {}
    for line in path.read_text(encoding="ascii").splitlines():
        match = re.fullmatch(r"([0-9a-f]{64})  (.+)", line)
        if not match:
            fail("SHA256SUMS contains a malformed line")
        name = match.group(2)
        relative = safe_relative(name, "SHA256SUMS entry")
        if len(relative.parts) != 1:
            fail("SHA256SUMS entries must be top-level filenames")
        if name in entries:
            fail(f"Duplicate SHA256SUMS entry: {name}")
        entries[name] = match.group(1)
    if not entries:
        fail("SHA256SUMS is empty")
    return entries


def validate_release_metadata(metadata, expected_version, expected_platforms):
    if not isinstance(metadata, dict) or set(metadata) != {
        "schemaVersion", "version", "tag", "platforms"
    }:
        fail("release.json does not match the release metadata schema")
    if (metadata["schemaVersion"] != SCHEMA_VERSION
            or isinstance(metadata["schemaVersion"], bool)):
        fail("Unsupported release.json schemaVersion")
    version = validate_version(metadata["version"])
    if expected_version is not None and version != validate_version(expected_version):
        fail("release.json version differs from the expected version")
    if metadata["tag"] != release_tag(version):
        fail("release.json tag does not match the Lab release version")
    platforms = metadata["platforms"]
    if not isinstance(platforms, dict) or not platforms:
        fail("release.json has no platform archives")
    if set(platforms) - set(PLATFORMS):
        fail("release.json has an unsupported platform")
    if expected_platforms is not None and set(platforms) != set(expected_platforms):
        fail("release.json platforms differ from the requested platforms")
    for platform, entry in platforms.items():
        if not isinstance(entry, dict) or set(entry) != {
            "platform", "kind", "appId", "workspace", "artifact", "archive"
        }:
            fail(f"Invalid metadata for {platform}")
        if entry["platform"] != platform or entry["kind"] != "simulator":
            fail(f"Invalid platform or kind for {platform}")
        validate_app_id(entry["appId"])
        workspace = entry["workspace"]
        if not isinstance(workspace, dict) or set(workspace) != {
            "name", "manifest", "config", "case"
        }:
            fail(f"Invalid workspace metadata for {platform}")
        if (not isinstance(workspace["name"], str) or not workspace["name"].strip()
                or workspace["manifest"] != "example.json"
                or workspace["config"] != "vilox.config.ts"):
            fail(f"Invalid workspace manifest metadata for {platform}")
        case_relative = safe_relative(workspace["case"], f"{platform} case")
        if (len(case_relative.parts) < 2 or case_relative.parts[0] != "cases"
                or not case_relative.name.endswith(".vilox.ts")):
            fail(f"Invalid case path for {platform}")
        if entry["artifact"] != PLATFORM_ARTIFACTS[platform]:
            fail(f"Invalid artifact path for {platform}")
        archive = entry["archive"]
        if not isinstance(archive, dict) or set(archive) != {
            "name", "format", "root", "size", "sha256"
        }:
            fail(f"Invalid archive metadata for {platform}")
        expected_root = archive_root(version, platform)
        if (archive["name"] != archive_name(version, platform)
                or archive["format"] != "tar.gz" or archive["root"] != expected_root
                or not isinstance(archive["size"], int) or isinstance(archive["size"], bool)
                or archive["size"] < 1
                or not isinstance(archive["sha256"], str) or not SHA256.fullmatch(archive["sha256"])):
            fail(f"Invalid archive checksum or name metadata for {platform}")
    return metadata


def verify_release_dir(release_dir, expected_version=None, expected_platforms=None):
    try:
        release = release_dir.expanduser().resolve(strict=True)
    except FileNotFoundError as error:
        raise ValueError(f"Release directory does not exist: {release_dir}") from error
    if not release.is_dir():
        fail(f"Release path is not a directory: {release_dir}")
    files = set()
    for path in release.iterdir():
        if path.is_symlink() or not path.is_file():
            fail(f"Release contains a non-regular entry: {path.name}")
        files.add(path.name)
    if "release.json" not in files or "SHA256SUMS" not in files:
        fail("Release must contain release.json and SHA256SUMS")
    try:
        metadata = json.loads((release / "release.json").read_text(encoding="utf-8"))
    except json.JSONDecodeError as error:
        raise ValueError("release.json is not valid JSON") from error
    metadata = validate_release_metadata(metadata, expected_version, expected_platforms)
    archives = {platform: entry["archive"]["name"] for platform, entry in metadata["platforms"].items()}
    expected_files = {"release.json", "SHA256SUMS", *archives.values()}
    if files != expected_files:
        fail("Release directory differs from the files described by release.json")
    checksums = parse_checksums(release / "SHA256SUMS")
    if set(checksums) != {"release.json", *archives.values()}:
        fail("SHA256SUMS does not list exactly release.json and the platform archives")
    for name, expected in checksums.items():
        if sha256_file(release / name) != expected:
            fail(f"SHA-256 mismatch for {name}")
    for platform, entry in metadata["platforms"].items():
        archive = entry["archive"]
        archive_path = release / archive["name"]
        if archive_path.stat().st_size != archive["size"]:
            fail(f"Size mismatch for {archive['name']}")
        if checksums[archive["name"]] != archive["sha256"]:
            fail(f"Checksum metadata mismatch for {archive['name']}")
        with tempfile.TemporaryDirectory(prefix="vilox-lab-verify-") as temporary:
            root = extract_archive(archive_path, archive["root"], Path(temporary))
            validate_workspace(root, platform, metadata["version"], entry)
    return metadata


def resolve_repository(value):
    if value:
        repository = value.strip()
        if not REPOSITORY.fullmatch(repository):
            fail("--repository must be OWNER/REPOSITORY")
        return repository
    result = subprocess.run(
        ["git", "-C", str(ROOT), "remote", "get-url", "origin"],
        capture_output=True, text=True,
    )
    if result.returncode != 0:
        fail("--repository is required when the checkout has no origin remote")
    remote = result.stdout.strip().rstrip("/")
    if remote.startswith("git@github.com:"):
        repository = remote[len("git@github.com:"):]
    elif remote.startswith("ssh://git@github.com/"):
        repository = remote[len("ssh://git@github.com/"):]
    elif remote.startswith("https://github.com/") or remote.startswith("http://github.com/"):
        repository = remote.split("github.com/", 1)[1]
    else:
        fail("--repository is required when origin is not a github.com repository")
    if repository.endswith(".git"):
        repository = repository[:-4]
    if not REPOSITORY.fullmatch(repository):
        fail("origin remote is not a GitHub OWNER/REPOSITORY URL")
    return repository


def current_commit():
    result = subprocess.run(
        ["git", "-C", str(ROOT), "rev-parse", "--verify", "HEAD"],
        capture_output=True, text=True,
    )
    if result.returncode != 0:
        return None
    commit = result.stdout.strip()
    return commit if re.fullmatch(r"[0-9a-f]{40,64}", commit) else None


def release_notes(version, metadata):
    lines = [
        f"Vilox Lab offline example {version}.",
        "",
        "Each platform archive is a standalone simulator workspace with the offline nickname case. "
        "Lab releases are versioned independently from Vilox.",
        "",
    ]
    for platform in PLATFORMS:
        entry = metadata["platforms"].get(platform)
        if entry:
            archive = entry["archive"]
            lines.append(f"- `{platform}`: `{archive['name']}` (`sha256 {archive['sha256']}`)")
    lines.extend(["", "Verify downloads with `SHA256SUMS` before extracting a workspace.", ""])
    return "\n".join(lines)


def publish_release(args):
    metadata = verify_release_dir(args.release)
    release = args.release.expanduser().resolve(strict=True)
    repository = resolve_repository(args.repository)
    version = metadata["version"]
    tag = metadata["tag"]
    assets = sorted(str(path) for path in release.iterdir())
    summary = {
        "version": version,
        "tag": tag,
        "repository": repository,
        "draft": bool(args.draft),
        "dryRun": bool(args.dry_run),
        "assets": [Path(path).name for path in assets],
    }
    if args.dry_run:
        print(json.dumps(summary, indent=2))
        return
    if shutil.which("gh") is None:
        fail("GitHub CLI (gh) is required to publish a release")
    with tempfile.TemporaryDirectory(prefix="vilox-lab-release-notes-") as temporary:
        notes = Path(temporary) / "notes.md"
        notes.write_text(release_notes(version, metadata), encoding="utf-8")
        command = [
            "gh", "release", "create", tag,
            *assets,
            "--repo", repository,
            "--title", f"Vilox Lab Example {version}",
            "--notes-file", str(notes),
        ]
        if args.draft:
            command.append("--draft")
        commit = current_commit()
        if commit:
            command.extend(["--target", commit])
        subprocess.run(command, check=True)
    print(json.dumps(summary, indent=2))


def build_parser():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)

    package = commands.add_parser(
        "package", help="Archive one or more simulator platforms from an offline example"
    )
    package.add_argument(
        "--example", type=Path, required=True,
        help="Offline example workspace produced by package-example.py",
    )
    package.add_argument(
        "--version", required=True,
        help="Independent Lab release version in SemVer format",
    )
    package.add_argument(
        "--output", type=Path, required=True,
        help="New or empty release directory",
    )
    package.add_argument(
        "--platform", action="append", choices=(*PLATFORMS, "all"),
        help="Platform to archive; repeat for several platforms (default: all)",
    )

    verify = commands.add_parser(
        "verify", help="Verify release metadata, checksums, and archive contents"
    )
    verify.add_argument("--release", type=Path, required=True, help="Release directory")
    verify.add_argument("--version", help="Require this Lab release version")
    verify.add_argument(
        "--platform", action="append", choices=(*PLATFORMS, "all"),
        help="Require this exact set of platforms",
    )

    publish = commands.add_parser(
        "publish", help="Publish a verified release directory to GitHub Releases"
    )
    publish.add_argument("--release", type=Path, required=True, help="Release directory")
    publish.add_argument("--repository", help="GitHub OWNER/REPOSITORY (default: origin remote)")
    publish.add_argument("--draft", action="store_true", help="Create the GitHub Release as a draft")
    publish.add_argument("--dry-run", action="store_true", help="Verify and show the publish target only")
    return parser


def main(argv=None):
    args = build_parser().parse_args(argv)
    try:
        if args.command == "package":
            package_release(args)
        elif args.command == "verify":
            platforms = normalize_platforms(args.platform, default_all=False)
            metadata = verify_release_dir(args.release, args.version, platforms)
            print(json.dumps({
                "verified": True,
                "version": metadata["version"],
                "tag": metadata["tag"],
                "platforms": list(metadata["platforms"]),
            }, indent=2))
        else:
            publish_release(args)
    except (
        OSError,
        ValueError,
        RuntimeError,
        subprocess.CalledProcessError,
        tarfile.TarError,
        zipfile.BadZipFile,
    ) as error:
        raise SystemExit(str(error)) from error


if __name__ == "__main__":
    main()
