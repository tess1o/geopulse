"""Compares the OpenAPI schema of Go with the one of Java, which must be the same: openapi.py [--go FILE] [--java FILE] [TAG or operation ID...]

Everything is compared, also the order of parameters and fields: each endpoint and all schemas it uses, and without arguments the rest of the document as well.
OPENAPI_GO is another way to name the file of Go, for several agents at once. The file of Java is the one of its build in ../backend/target/openapi, made by
"./mvnw -pl backend -am package -DskipTests -Dmaven.test.skip=true"; the one in ../docs/openapi is as old as the last release."""
import argparse
import collections
import json
import os
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parents[1]
parser = argparse.ArgumentParser()
parser.add_argument("--go", default=os.environ.get("OPENAPI_GO", ROOT / "bin/openapi/openapi.json"))
parser.add_argument("--java", default=ROOT / "../backend/target/openapi/openapi.json")
parser.add_argument("only", nargs="*")
arguments = parser.parse_args()
GO, JAVA = (json.loads(pathlib.Path(f).read_text()) for f in (arguments.go, arguments.java))

compared = collections.Counter()
different = []


def short(value):
    return json.dumps(value, ensure_ascii=False)[:230]


def differ(where, java, go):
    """Compares two values completely, and the schemas they refer to."""
    if isinstance(java, dict) and isinstance(go, dict):
        for name in [*java, *(n for n in go if n not in java)]:
            if name not in go:
                different.append(f"{where}.{name}: only in Java: {short(java[name])}")
            elif name not in java:
                different.append(f"{where}.{name}: only in Go: {short(go[name])}")
            else:
                differ(f"{where}.{name}", java[name], go[name])
        if where.endswith(".properties") and java.keys() == go.keys() and list(java) != list(go):
            different.append(f"{where}: another order: Java {short(list(java))}, Go {short(list(go))}")
        return
    if where.endswith(".required") and isinstance(java, list) and isinstance(go, list):
        java, go = sorted(java), sorted(go)  # a set: the order of these names means nothing
    if isinstance(java, list) and isinstance(go, list):
        if all(isinstance(v, dict) and "name" in v for v in java + go):  # parameters and tags
            a, b = [v["name"] for v in java], [v["name"] for v in go]
            if a != b:
                different.append(f"{where}: Java {short(a)}, Go {short(b)}")
            java, go = ({v["name"]: v for v in x if v["name"] in a and v["name"] in b} for x in (java, go))
            for name in java:
                differ(f"{where}.{name}", java[name], go[name])
            return
        if len(java) == len(go):
            for i, (a, b) in enumerate(zip(java, go)):
                differ(f"{where}[{i}]", a, b)
            return
    compared["values"] += 1
    if java != go or isinstance(java, bool) != isinstance(go, bool):
        different.append(f"{where}: Java {short(java)}, Go {short(go)}")
    elif isinstance(java, str) and java.startswith("#/components/schemas/"):
        schema(java.split("/")[-1])


seen = set()


def schema(name):
    if name in seen:
        return
    seen.add(name)
    compared["schemas"] += 1
    differ(name, *(d["components"]["schemas"].get(name) for d in (JAVA, GO)))


def endpoints(document):
    return {f"{method.upper()} {path}": o for path, item in document["paths"].items() for method, o in item.items()
            if not arguments.only or {*o["tags"], o["operationId"]} & set(arguments.only)}


java, go = endpoints(JAVA), endpoints(GO)
for route in java:
    if route in go:
        compared["endpoints"] += 1
        differ(route, java[route], go[route])
missing, only = [r for r in java if r not in go], [r for r in go if r not in java]
if not arguments.only:
    differ("paths", list(JAVA["paths"]), list(GO["paths"]))
    GO["info"]["version"] = JAVA["info"]["version"]
    for part in ("openapi", "info", "servers", "tags", "x-tagGroups"):
        differ(part, JAVA[part], GO[part])
    differ("securitySchemes", *(d["components"]["securitySchemes"] for d in (JAVA, GO)))
    for name in {*JAVA["components"]["schemas"], *GO["components"]["schemas"]}:
        schema(name)
    differ("parts of the document", sorted(JAVA), sorted(GO))

print("compared:", ", ".join(f"{n} {what}" for what, n in compared.items()))
print(f"{len(missing)} endpoints only in Java: {missing[:400]}")
print(f"{len(only)} endpoints only in Go: {only}")
print(f"{len(different)} differences")
print("\n".join(different))
sys.exit(1 if different or missing or only or not compared["endpoints"] else 0)
