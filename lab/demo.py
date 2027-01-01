import argparse
import itertools
import json
import subprocess
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
PG = ROOT / "testdata/upgrade/postgres"
PAGE = ROOT / "docs/demo.html"
START = '<script type="application/json" id="reports">'
END = '</script>'


def read(path):
    return json.loads((PG / path).read_text())


def pod(name, direct=False, switch=False):
    manifest = read(f"schema/{name}.yaml")
    spec = manifest["spec"]
    container = spec["containers"][0]
    container["env"] = [e for e in container["env"] if e["name"] == "PGDATA"]
    del container["command"]
    if direct:
        container["command"] = ["postgres"]
    if switch:
        spec["volumes"][0]["persistentVolumeClaim"]["claimName"] = "replacement"
    return manifest


def evaluate(binary, work, switch, rename, direct):
    profile = read("permissions/profile.json")
    migration = read("schema/profile.json")["schemaMigrations"][0 if rename else 1]
    migration["subject"] = "apps/Pod/db/app/db"
    profile["schemaMigrations"] = [migration]
    new = pod("rename" if rename else "additive", direct, switch)
    for path, obj in (("site.json", profile), ("old.yaml", pod("old")), ("new.yaml", new)):
        (work / path).write_text(json.dumps(obj))
    command = [binary, "check", "new.yaml", "--baseline", "old.yaml", "--namespace", "apps",
               "--upgrade", "--profile", "site.json", "--images", PG / "current",
               "--baseline-images", PG / "baseline", "--format", "json",
               "--as-of", "2027-01-01T00:00:00Z"]
    summary = {}
    for strict in (False, True):
        result = subprocess.run(command + (["--strict"] if strict else []), cwd=work, stdout=subprocess.PIPE)
        report = json.loads(result.stdout)
        code = result.returncode
        if code not in (0, 1, 2) or report["gate"]["exitCode"] != code or report["errors"]:
            raise ValueError("CLI did not produce a valid review")
        checks = {r["key"]["assertion"]: [r["verdict"], r["reasonCode"]] for r in report["results"]}
        if strict and checks != summary["checks"]:
            raise ValueError("strict mode changed the findings")
        summary["strict" if strict else "exit"] = code
        summary["checks"] = checks
    return summary


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("binary", type=Path)
    parser.add_argument("--write", action="store_true")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as temp:
        reports = {"".join(map(str, bits)): evaluate(args.binary.resolve(), Path(temp), *bits)
                   for bits in itertools.product((0, 1), repeat=3)}
    before, rest = PAGE.read_text().split(START, 1)
    saved, after = rest.split(END, 1)
    if args.write:
        content = json.dumps(reports, sort_keys=True, separators=(",", ":")).replace("<", "\\u003c")
        PAGE.write_text(before + START + content + END + after)
    elif reports != json.loads(saved):
        raise ValueError("demo findings differ from the built checker")
    print("Verified eight PostgreSQL transitions in default and strict mode")


if __name__ == "__main__":
    main()
