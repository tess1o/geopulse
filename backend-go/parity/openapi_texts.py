"""Takes the texts of the OpenAPI schema of Java over into the Go code: openapi_texts.py PACKAGE...

It changes what is still empty: the comments of handlers that are registered with an operation ID, the descriptions "" and the examples of parameters
in methods Read, and comments and examples of fields of types with //openapi:schema. What it cannot place is printed. Run gofmt afterwards."""
import json
import pathlib
import re
import sys
import textwrap

ROOT = pathlib.Path(__file__).resolve().parents[1]
JAVA = json.loads((ROOT / "../backend/target/openapi/openapi.json").read_text())
SCHEMAS = JAVA["components"]["schemas"]
OPERATIONS = {o["operationId"]: o for item in JAVA["paths"].values() for o in item.values()}
WIDTH = 150
USUAL = {"200": "OK", "201": "Created", "202": "Accepted", "204": "No Content"}


def comment(text, indent=""):
    paragraphs = [textwrap.wrap(p, WIDTH, break_long_words=False, break_on_hyphens=False) for p in text.split("\n\n")]
    return "\n".join(f"{indent}// {line}".rstrip() for i, p in enumerate(paragraphs) for line in ([""] if i else []) + p)


def go(value):
    return json.dumps(value, ensure_ascii=False)


def handlers(text, name):
    for operation_id, handler in re.findall(r'"\w+ /[^"]*", "(\w+)", \w+\.(\w+)', text):
        o = OPERATIONS.get(operation_id)
        declared = re.search(rf"((?://.*\n)*)func \([^)]*\) {handler}\(", text)
        if not o or not declared:
            print(f"{name}: {operation_id}: {'not in the Java schema' if not o else 'no method ' + handler}")
            continue
        if "\n//\n" in declared[1]:
            continue
        description = re.sub(r"\n\n\*\*(Internal|Access):\*\*.*", "", o["description"], flags=re.S)
        doc = comment(o["summary"] + "\n\n" + description)
        good, answer = next((s, r) for s, r in o["responses"].items() if s[0] == "2")
        if answer["description"] != USUAL[good]:
            doc += f"\n//\n//openapi:answer {answer['description']}"
        if declared[1]:
            print(f"{name}: {handler} loses its comment: {declared[1].strip()}")
        text = text[: declared.start()] + doc + "\n" + text[declared.end(1):]
    return text


def parameters(text, name, operations):
    def fill(m):
        call, parameter = m[1], m[2]
        known = [p for o in operations for p in o.get("parameters", []) if p["name"] == parameter]
        texts = {p.get("description", "") for p in known}
        if len(texts) != 1:
            print(f"{name}: parameter {parameter}: {sorted(texts) or 'not in the Java schema'}")
            return m[0]
        examples = {go(p["example"]) for p in known if "example" in p}
        return f"{call}{go(texts.pop())}{', ' + examples.pop() if len(examples) == 1 else ''})"
    return re.sub(r'(p\.(?:Path|Query|QueryWith|Header)\("([\w-]+)", [^\n]*?)""\)', fill, text)


def fields(text, name):
    """Fields of embedded structs are those of the type that embeds them."""
    bodies = {m[1]: m for m in re.finditer(r"^type (\w+)(?:\[[^\]]*\])? struct ?\{(.*?)\}?$(.*?)(?=^\}|\Z|^\w|^//)", text, flags=re.M | re.S)}
    schema = dict(re.findall(r"^//openapi:schema (\w+)\n(?:type )(\w+)", text, flags=re.M))
    wanted = {}  # type to properties
    for java, type_ in schema.items():
        properties = SCHEMAS.get(java, {}).get("properties")
        if properties is None:
            print(f"{name}: {type_}: {java} {'has no properties' if java in SCHEMAS else 'is not in the Java schema'}")
            continue
        wanted.setdefault(type_, {}).update(properties)
        inner = re.search(rf"^type {type_} struct ?\{{(.*?)\n?\}}", text, flags=re.M | re.S)
        for embedded in re.findall(r"^\s*(\w+)\s*$", inner[1] if inner else "", flags=re.M):
            wanted.setdefault(embedded, {}).update(properties)
    for type_, properties in wanted.items():
        m = re.search(rf"^type {type_} struct \{{\n(.*?)^\}}", text, flags=re.M | re.S)
        if not m:
            continue
        lines, before = [], ""
        for line in m[1].splitlines():
            tag = re.search(r'`json:"(\w+)[^"`]*"', line)
            p = properties.get(tag[1], {}) if tag else {}
            if p.get("description") and not before.strip().startswith("//"):
                lines.append(comment(p["description"], "\t"))
            if "example" in p and 'example:"' not in line:
                e = p["example"]
                e = e if isinstance(e, str) else json.dumps(e, ensure_ascii=False)
                if "`" in e:
                    print(f"{name}: {type_}.{tag[1]}: the example does not fit into a tag: {e}")
                else:
                    line = line.replace(tag[0], tag[0] + f" example:{go(e)}")
            lines.append(line)
            before = line
        text = text[: m.start(1)] + "\n".join(lines) + "\n" + text[m.end(1):]
    return text


def examples(package, operations):
    for o in operations:
        for content in o.get("requestBody", {}).get("content", {}).values():
            for name, e in content.get("examples", {}).items():
                file = ROOT / "internal" / package / "examples" / f"{o['operationId']}.{name}.json"
                file.parent.mkdir(exist_ok=True)
                file.write_text(json.dumps(e["value"], ensure_ascii=False, indent=2) + "\n")


for package in sys.argv[1:]:
    files = [f for f in sorted((ROOT / "internal" / package).glob("*.go")) if not f.name.endswith("_test.go")]
    ids = re.findall(r'"\w+ /[^"]*", "(\w+)"', "".join(f.read_text() for f in files))
    operations = [OPERATIONS[i] for i in ids if i in OPERATIONS]
    examples(package, operations)
    for f in files:
        before = f.read_text()
        after = fields(parameters(handlers(before, f.name), f.name, operations), f.name)
        if after != before:
            f.write_text(after)
            print(f"{f.relative_to(ROOT)} changed")
