#!/usr/bin/env python3
"""Render and validate the winget manifests for Decionis.Spindle.

  render   --version 0.12.0 --checksums checksums.txt --out DIR
  validate DIR [--schema-dir DIR]

render fills packaging/winget/template from a GoReleaser checksums.txt and
the two Windows zip names. validate checks the three files against the
official winget JSON schemas, downloaded at a pinned commit and verified by
SHA-256. validate needs `pip install jsonschema pyyaml`; render needs only
the standard library. It never contacts winget-pkgs and never needs a token.
"""
import argparse
import hashlib
import json
import re
import sys
import tempfile
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
TEMPLATE = ROOT / "packaging" / "winget" / "template"
FILES = (
    "Decionis.Spindle.yaml",
    "Decionis.Spindle.installer.yaml",
    "Decionis.Spindle.locale.en-US.yaml",
)
DEFAULT_REPO = "decionis/spindle"
VERSION_RE = re.compile(r"^[0-9]+\.[0-9]+\.[0-9]+$")  # no pre-release goes to winget
SHA_RE = re.compile(r"^[0-9a-fA-F]{64}$")

# microsoft/winget-cli at this commit, schemas/JSON/manifests/v1.12.0/.
SCHEMA_COMMIT = "efcb928ba96d314bc8aee8682a1af3588bb8e3f1"
SCHEMA_URL = (
    "https://raw.githubusercontent.com/microsoft/winget-cli/"
    + SCHEMA_COMMIT
    + "/schemas/JSON/manifests/v1.12.0/manifest.{kind}.1.12.0.json"
)
SCHEMAS = {  # manifest file -> (schema kind, SHA-256 of the schema file)
    "Decionis.Spindle.yaml": ("version", "0cdf9c17a0d19221a3612980c95a47d120c4ce532157177aa6af4368a8a78273"),
    "Decionis.Spindle.installer.yaml": ("installer", "47de5aefdea4e7ccbc8ab4e32e8230671300054bd4f688cd7ca8bdebf459f006"),
    "Decionis.Spindle.locale.en-US.yaml": ("defaultLocale", "b87eaa2252daf0bc9b2d495a3f7f5547b8b36236bdcc0543cf9f7403bd56707e"),
}


def parse_checksums(text):
    sums = {}
    for line in text.splitlines():
        parts = line.split()
        if len(parts) == 2 and SHA_RE.match(parts[0]):
            sums[parts[1].lstrip("*")] = parts[0].upper()
    return sums


def render(version, checksums_text, repo=DEFAULT_REPO):
    """Return {file name: text} for one version. Raises ValueError."""
    if not VERSION_RE.match(version):
        raise ValueError("version must look like 1.2.3 (no v, no pre-release), got %r" % version)
    if not re.match(r"^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$", repo):
        raise ValueError("repo must look like owner/name, got %r" % repo)
    sums = parse_checksums(checksums_text)
    values = {"VERSION": version}
    for key, arch in (("X64", "amd64"), ("ARM64", "arm64")):
        zipname = "spindle_%s_windows_%s.zip" % (version, arch)
        if zipname not in sums:
            raise ValueError("checksums.txt has no SHA-256 for %s" % zipname)
        values[key + "_URL"] = "https://github.com/%s/releases/download/v%s/%s" % (repo, version, zipname)
        values[key + "_SHA256"] = sums[zipname]
    out = {}
    for name in FILES:
        text = (TEMPLATE / name).read_text(encoding="utf-8")
        for key, val in values.items():
            text = text.replace("@%s@" % key, val)
        left = re.findall(r"@[A-Z0-9_]+@", text)
        if left:
            raise ValueError("unfilled placeholder in %s: %s" % (name, left[0]))
        out[name] = text
    return out


def fetch_schema(kind, want_sha, cache):
    path = cache / ("manifest.%s.1.12.0.json" % kind)
    if not path.exists():
        cache.mkdir(parents=True, exist_ok=True)
        with urllib.request.urlopen(SCHEMA_URL.format(kind=kind), timeout=30) as r:
            path.write_bytes(r.read())
    got = hashlib.sha256(path.read_bytes()).hexdigest()
    if got != want_sha:
        raise ValueError("schema %s has SHA-256 %s, expected %s" % (path.name, got, want_sha))
    return json.loads(path.read_text(encoding="utf-8"))


def validate(directory, cache):
    import jsonschema
    import yaml

    problems = []
    for name, (kind, sha) in SCHEMAS.items():
        path = Path(directory) / name
        if not path.is_file():
            problems.append("%s: missing" % name)
            continue
        doc = yaml.safe_load(path.read_text(encoding="utf-8"))
        schema = fetch_schema(kind, sha, cache)
        for err in jsonschema.Draft4Validator(schema).iter_errors(doc):
            problems.append("%s: %s: %s" % (name, "/".join(map(str, err.path)) or "(root)", err.message))
    versions = set()
    for name in FILES:
        p = Path(directory) / name
        if p.is_file():
            versions.add(str(yaml.safe_load(p.read_text(encoding="utf-8")).get("PackageVersion")))
    if len(versions) > 1:
        problems.append("PackageVersion differs between files: %s" % sorted(versions))
    return problems


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    r = sub.add_parser("render")
    r.add_argument("--version", required=True)
    r.add_argument("--checksums", required=True)
    r.add_argument("--out", required=True)
    r.add_argument("--repo", default=DEFAULT_REPO)
    v = sub.add_parser("validate")
    v.add_argument("dir")
    v.add_argument("--schema-dir", default=str(Path(tempfile.gettempdir()) / ("winget-schemas-" + SCHEMA_COMMIT[:8])))
    a = ap.parse_args(argv)
    try:
        if a.cmd == "render":
            files = render(a.version, Path(a.checksums).read_text(encoding="utf-8"), a.repo)
            out = Path(a.out)
            out.mkdir(parents=True, exist_ok=True)
            for name, text in files.items():
                (out / name).write_text(text, encoding="utf-8", newline="\n")
            print("wrote %d manifests for %s to %s" % (len(files), a.version, out))
        else:
            problems = validate(a.dir, Path(a.schema_dir))
            for p in problems:
                print("error: " + p, file=sys.stderr)
            if problems:
                return 1
            print("manifests in %s match the winget 1.12.0 schemas" % a.dir)
    except (ValueError, OSError) as e:
        print("error: %s" % e, file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
