"""Keeps parity/test-map.toml up to date: which Java test class is ported, and where to.

  test-map.py          adds new Java test classes as pending, removes those that are gone, and prints the state
  test-map.py --check  only checks (go test does this): every class is listed, every Go test that is named exists

Edit status, go and reason by hand. status: ported (everything it proves), partial (reason says what is missing), pending,
skipped (it proves nothing a Go backend can have; reason says why)."""
import pathlib
import re
import sys
import tomllib

here = pathlib.Path(__file__).parent
java = here / "../../backend/src/test/java"
path = here / "test-map.toml"
root = "org.github.tess1o.geopulse."

# Order of the work in PORTING.md. The first prefix that fits decides; the rest gets the name of its Java package.
MODULES = [("favorites", "favorites"), ("streaming.rebuild.Favorite", "favorites"), ("auth", "auth"), ("user", "user"), ("notes", "notes"),
           ("friends", "friends"), ("notifications", "notifications"), ("gpssource", "gps"), ("gps", "gps"), ("geocoding", "geocoding"),
           ("streaming", "timeline"), ("shared.service.LocationPointResolver", "timeline"), ("trips", "trips"), ("ai", "ai"), ("mcp", "ai"),
           ("importdata", "import-export"), ("exportimport", "import-export"), ("export", "import-export"), ("shared", "web")]

HEADER = """# Java test classes and the Go tests that prove the same. Kept by parity/test-map.py, which explains the fields.
"""


def classes():
    found = {}
    for file in sorted(java.rglob("*.java")):
        text = file.read_text()
        if not re.search(r"@(Test|ParameterizedTest|RepeatedTest|TestFactory)\b", text):
            continue
        name = str(file.relative_to(java)).removesuffix(".java").replace("/", ".")
        short = name.removeprefix(root)
        module = next((m for prefix, m in MODULES if short.startswith(prefix)), short.split(".")[0] if "." in short else "app")
        found[name] = {"module": module, "kind": "integration" if "@QuarkusTest" in text else "unit"}
    return found


def write(entries):
    lines = [HEADER]
    for name, e in sorted(entries.items(), key=lambda x: (x[1]["module"], x[0])):
        lines.append(f'[[class]]\njava = "{name}"\nmodule = "{e["module"]}"\nkind = "{e["kind"]}"\nstatus = "{e["status"]}"')
        if e.get("go"):
            lines.append("go = [" + ", ".join(f'"{g}"' for g in e["go"]) + "]")
        if e.get("reason"):
            lines.append('reason = "' + e["reason"].replace("\\", "\\\\").replace('"', '\\"') + '"')
        lines.append("")
    path.write_text("\n".join(lines))


entries = {e.pop("java"): e for e in tomllib.loads(path.read_text())["class"]} if path.exists() else {}
found = classes()
if "--check" in sys.argv:
    problems = [f"{n} is missing" for n in found.keys() - entries.keys()] + [f"{n} is gone in Java" for n in entries.keys() - found.keys()]
    for name, e in entries.items():
        if e["status"] not in ("ported", "partial", "pending", "skipped"):
            problems.append(f"{name}: unknown status {e['status']}")
        if e["status"] in ("partial", "skipped") and not e.get("reason"):
            problems.append(f"{name}: {e['status']} without a reason")
        if e["status"] in ("ported", "partial") and not e.get("go"):
            problems.append(f"{name}: {e['status']} without Go tests")
        for file in e.get("go", []):
            if not (here / ".." / file).exists():
                problems.append(f"{name}: {file} does not exist")
    if problems:
        sys.exit("\n".join(sorted(problems)) + "\nrun parity/test-map.py")
else:
    entries = {n: entries.get(n, {"status": "pending"}) | found[n] for n in found}
    write(entries)
modules = {}
for e in entries.values():
    count = modules.setdefault(e["module"], {})
    count[e["status"]] = count.get(e["status"], 0) + 1
if "--check" not in sys.argv:
    for module, count in sorted(modules.items()):
        print(f"{module:16}", *(f"{status} {n}" for status, n in sorted(count.items())))
total = {}
for count in modules.values():
    for status, n in count.items():
        total[status] = total.get(status, 0) + n
print(f"{len(entries)} classes:", *(f"{n} {status}" for status, n in sorted(total.items())))
