import argparse
import itertools
import json
import subprocess
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
PG = ROOT / "testdata/upgrade/postgres"
PAGE = ROOT / "docs/testing/postgresql.md"
COLUMNS = {
    "storage.continuity": "Mount",
    "storage.permissions": "Mode",
    "schema.upgrade": "New reader",
    "schema.rollback": "Old reader",
}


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
        if len(checks) != len(report["results"]) or len(checks) != 8:
            raise ValueError("expected eight distinct checks for the database Pod")
        if strict and checks != summary["checks"]:
            raise ValueError("strict mode changed the findings")
        summary["strict" if strict else "exit"] = code
        summary["checks"] = checks
    return summary


def row(values):
    return "| " + " | ".join(map(str, values)) + " |"


def tables(binary, work):
    headings = ["Claim", "Column", "Startup", *COLUMNS.values(), "Exit", "Strict"]
    lines = [row(headings), row(["---"] * len(headings))]
    reasons = set()
    common = None
    for switch, rename, direct in itertools.product((False, True), repeat=3):
        result = evaluate(binary, work, switch, rename, direct)
        checks = result["checks"]
        other = {k: v for k, v in checks.items() if k not in COLUMNS}
        if common is not None and common != other:
            raise ValueError("shared findings changed between upgrade plans")
        common = other
        lines.append(row([
            "replacement" if switch else "records",
            "Rename" if rename else "Add",
            "Direct" if direct else "Entrypoint",
            *(checks[key][0] for key in COLUMNS),
            result["exit"], result["strict"],
        ]))
        for key, (verdict, reason) in checks.items():
            reasons.add((key, verdict, reason))
    lines.extend(["", "### Reason codes", "", "| Assertion | Verdict | Recorded reason |", "|---|---|---|"])
    for key, verdict, reason in sorted(reasons):
        lines.append(row([f"`{key}`", verdict, f"`{reason}`"]))
    return "\n".join(lines)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("binary", type=Path)
    parser.add_argument("--write", action="store_true")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as temp:
        actual = tables(args.binary.resolve(), Path(temp))
    start = "## Recorded checks\n\n"
    end = "\n\n## Interpretation"
    before, rest = PAGE.read_text().split(start, 1)
    saved, after = rest.split(end, 1)
    if args.write:
        PAGE.write_text(before + start + actual + end + after)
    elif saved != actual:
        raise ValueError("recorded PostgreSQL results differ from the built checker")
    print("Verified eight PostgreSQL transitions in default and strict mode")


if __name__ == "__main__":
    main()
