"""Prints how much of the Java backend is ported: endpoints, tests and environment variables. A Go route counts when it is there; whether its module is
finished says NEXT.md. With --missing it lists the Java endpoints without a Go route."""
import pathlib
import re
import sys
import tomllib

here = pathlib.Path(__file__).parent
java = here / "../../backend/src/main/java"
constants = {}


def value(expression):
    parts = re.findall(r'"([^"]*)"|(?:ApiPaths\.)?([A-Z][A-Z_0-9]+)', expression)
    return "".join(text or constants.get(name, "?" + name if name else "") for text, name in parts)


for name, expression in re.findall(r"String (\w+) = ([^;]+);", next(java.rglob("ApiPaths.java")).read_text()):
    constants[name] = value(expression)


def normal(verb, path):
    path = re.sub(r"\{[^}]*\}+", "{}", "/" + path.strip("/")).removeprefix("/api/v1")
    return verb + " " + re.sub(r"//+", "/", path).rstrip("/")


wanted = {}
for file in java.rglob("*.java"):
    text = file.read_text()
    root = re.search(r"@Path\(([^\n]*)\)\s*\n(?:(?!^(?:public|abstract)).*\n)*?public (?:abstract )?(?:final )?class", text, re.M)
    if not root or not re.search(r"^\s+@(GET|POST|PUT|PATCH|DELETE)\b", text, re.M):
        continue
    body = text[root.end():]
    verbs = list(re.finditer(r"^    @(GET|POST|PUT|PATCH|DELETE)\b", body, re.M))
    for m in verbs:
        # The annotations of the method stand between the end of the one before and its name.
        start = max(body.rfind("\n    }\n", 0, m.start()), body.rfind(";\n", 0, m.start()), 0)
        end = re.compile(r"^    (?:public|private|protected) ", re.M).search(body, m.end())
        own = re.search(r"^    @Path\((.*)\)", body[start:end.start() if end else None], re.M)
        wanted[normal(m[1], value(root[1]) + "/" + (value(own[1]) if own else ""))] = file.stem
ours = set()
for file in (here / "../internal").rglob("*.go"):
    if file.name.endswith("_test.go"):
        continue
    text = file.read_text()
    ours |= {normal(*m) for m in re.findall(r'r\.(?:User|Public|Admin|AdminView)\("([A-Z]+) ([^"]+)"', text)}
    ours |= {normal(verb, "/gps/ingest" + path) for verb, path in re.findall(r'\{"(GET|POST)", "(/[^"]+)", "[^"]*", h\.', text)}
    ours |= {normal(*m) for line in re.findall(r"// Two endpoints: ([^.]+)\.", text) for m in re.findall(r"([A-Z]+) (/\S+)", line)}
done = wanted.keys() & ours
tests = tomllib.loads((here / "test-map.toml").read_text())["class"]
count = lambda *status: sum(t["status"] in status for t in tests)
variables = len(set(re.findall(r"\$\{([A-Z][A-Z0-9_]+)", (here / "../../backend/src/main/resources/application.properties").read_text())))
missing = len((here / "env-missing.txt").read_text().split())
share = lambda part, all: f"{part} of {all} ({100 * part / all:.0f}%)"
print("endpoints:            ", share(len(done), len(wanted)))
print("test classes settled: ", share(count("ported", "skipped"), len(tests)), f"and {count('partial')} partly")
ignored = len((here / "env-ignored.txt").read_text().splitlines())
print("environment variables:", share(variables - ignored - missing, variables - ignored), f"and {ignored} ignored on purpose")
if "--missing" in sys.argv:
    for route in sorted(wanted.keys() - ours, key=lambda r: r.split(" ")[1]):
        print("  -", route, wanted[route])
    print("only in Go:", *sorted(ours - wanted.keys()), sep="\n  + ")
