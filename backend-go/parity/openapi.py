"""Compares the OpenAPI schema of Go (make openapi) with the one of Java: openapi.py [-v] [TAG...]

It walks through every endpoint that both have, from the parameters to the last field of the answers, and prints how much was compared. Differences with a
reason are counted per reason (-v shows them), all others are listed, and the script fails. Endpoints that only one of them has are listed as well."""
import collections
import json
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parents[1]
GO = json.loads((ROOT / "openapi/openapi.json").read_text())
JAVA = json.loads((ROOT / "../docs/openapi/openapi.json").read_text())
VERBOSE = "-v" in sys.argv
TAGS = [a for a in sys.argv[1:] if a != "-v"]

compared = collections.Counter()
explained = collections.defaultdict(list)
open_ = []
walked = set()


def reason(where, what, java, go, answer):
    """Why this difference is right, or None."""
    if answer and what in ("required", "nullable"):
        return "Go says which fields of an answer are always there and which can be null"
    if java is None and where.endswith(" content"):
        return "Go says what an endpoint answers where Java says nothing"
    if what == "status" and java is None and go in ("400", "404"):
        return "Go names the errors that follow from parameters and bodies"
    if what == "description" and go in ("Bad Request", "Not Found") and java is None:
        return "Go names the errors that follow from parameters and bodies"
    if "ApiProblemResponse" in where and java is None:
        return "Go also has the fields of errors that Java adds without saying so"
    if "ApiProblemResponse" in where or "ApiViolation" in where:
        return "errors: Go does not list all codes yet"
    return None


def differ(where, what, java, go, answer=False):
    compared[what] += 1
    if java == go:
        return
    why = reason(where, what, java, go, answer)
    line = f"{where}: {what}: Java {json.dumps(java, ensure_ascii=False)[:160]}, Go {json.dumps(go, ensure_ascii=False)[:160]}"
    if why:
        explained[why].append(line)
    else:
        open_.append(line)


def resolve(document, schema):
    """The schema with what stands beside a reference, and the name of the reference."""
    name = None
    while "$ref" in schema or "allOf" in schema:
        inner = schema["allOf"][0] if "allOf" in schema else schema
        beside = {k: v for k, v in schema.items() if k not in ("$ref", "allOf")}
        if "$ref" not in inner:
            schema = {**inner, **beside}
            continue
        name = inner["$ref"].split("/")[-1]
        schema = {**document["components"]["schemas"][name], **beside}
    return schema, name


PLAIN = ("type", "format", "description", "example", "default", "pattern", "minLength", "maxLength", "minimum", "exclusiveMinimum", "maximum", "minItems", "maxItems", "nullable")


def schemas(where, java, go, answer):
    (java, java_name), (go, go_name) = resolve(JAVA, java), resolve(GO, go)
    if {java_name, go_name} & {"UUID", "Instant"}:  # Java writes them out in some places
        java_name = go_name = None
    differ(where, "name", java_name, go_name)
    if go_name:
        where = go_name
        if (go_name, answer) in walked:
            return
        walked.add((go_name, answer))
        compared["schemas"] += 1
    for what in PLAIN:
        differ(where, what, java.get(what), go.get(what), answer)
    differ(where, "enum", sorted(java.get("enum", [])), sorted(go.get("enum", [])))
    differ(where, "required", sorted(java.get("required", [])), sorted(go.get("required", [])), answer)
    a, b = java.get("properties", {}), go.get("properties", {})
    for name in [*a, *(n for n in b if n not in a)]:
        differ(f"{where}.{name}", "field", name if name in a else None, name if name in b else None)
        if name in a and name in b:
            schemas(f"{where}.{name}", a[name], b[name], answer)
    if a.keys() == b.keys():
        differ(where, "order of the fields", list(a), list(b))
    for inner in ("items", "additionalProperties"):
        x, y = java.get(inner), go.get(inner)
        differ(where, inner, isinstance(x, dict), isinstance(y, dict))
        if isinstance(x, dict) and isinstance(y, dict):
            schemas(f"{where}[]", x, y, answer)


def contents(where, java, go, answer):
    for kind in sorted({*java, *go}):
        differ(f"{where} content", "media type", kind if kind in java else None, kind if kind in go else None)
        if kind in java and kind in go:
            schemas(where, java[kind].get("schema", {}), go[kind].get("schema", {}), answer)


def operations(where, java, go):
    for what in ("operationId", "summary", "description", "tags", "x-internal", "security"):
        differ(where, what, java.get(what), go.get(what))
    a, b = ({(p["in"], p["name"]): p for p in o.get("parameters", [])} for o in (java, go))
    differ(where, "parameters", sorted(a), sorted(b))
    for key in a.keys() & b.keys():
        for what in ("description", "required", "example"):
            differ(f"{where} {key[1]}", what, a[key].get(what), b[key].get(what))
        schemas(f"{where} {key[1]}", a[key]["schema"], b[key]["schema"], False)
    a, b = java.get("requestBody", {}), go.get("requestBody", {})
    differ(where, "body required", a.get("required"), b.get("required"))
    contents(where + " body", a.get("content", {}), b.get("content", {}), False)
    a, b = java["responses"], go["responses"]
    for status in sorted({*a, *b}):
        differ(where, "status", status if status in a else None, status if status in b else None)
        if status in a and status in b:
            differ(f"{where} {status}", "description", a[status].get("description"), b[status].get("description"))
            contents(f"{where} {status}", a[status].get("content", {}), b[status].get("content", {}), True)


def routes(document):
    return {f"{m.upper()} {p}": o for p, item in document["paths"].items() for m, o in item.items() if not TAGS or set(TAGS) & set(o["tags"])}


java, go = routes(JAVA), routes(GO)
for route in sorted(java.keys() & go.keys()):
    compared["endpoints"] += 1
    operations(route, java[route], go[route])
for name in {t for o in go.values() for t in o["tags"]}:
    x, y = (next((t for t in d["tags"] if t["name"] == name), None) for d in (JAVA, GO))
    differ(name, "tag", x, y)
    x, y = (next((g["name"] for g in d["x-tagGroups"] if name in g["tags"]), None) for d in (JAVA, GO))
    differ(name, "group", x, y)
if not TAGS:
    differ("document", "groups", JAVA["x-tagGroups"], GO["x-tagGroups"])
differ("document", "security schemes", JAVA["components"]["securitySchemes"], GO["components"]["securitySchemes"])

print(f"{len(go)} endpoints in Go, {len(java)} in Java; compared: " + ", ".join(f"{n} {what}" for what, n in compared.most_common()))
for why, lines in explained.items():
    print(f"{len(lines)} explained: {why}")
    for line in lines if VERBOSE else []:
        print("    " + line)
only = sorted(go.keys() - java.keys())
missing = sorted(java.keys() - go.keys())
print(f"only in Go: {len(only)} {only[:20]}; only in Java: {len(missing)} {missing[:20]}")
print(f"{len(open_)} differences without a reason")
print("\n".join(open_))
sys.exit(1 if open_ or missing or not compared["endpoints"] else 0)
