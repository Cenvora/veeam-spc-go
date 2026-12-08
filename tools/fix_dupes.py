"""Add x-go-name to component schemas whose Go type names collide.

Older VSPC specs contain inline schemas whose generated names collide with a
component schema (e.g. Company.permissions vs CompanyPermissions). Usage:
python tools/fix_dupes.py <spec.json> <typename> ...
"""
import json
import sys

path, names = sys.argv[1], sys.argv[2:]
d = json.load(open(path, encoding="utf-8"))
schemas = d["components"]["schemas"]
for n in names:
    if n in schemas:
        schemas[n]["x-go-name"] = n + "Schema"
    else:
        print("no component", n)
json.dump(d, open(path, "w", encoding="utf-8"), indent=2)
