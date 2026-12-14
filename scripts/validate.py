"""Validate rendered resources offline against Kubernetes OpenAPI v2."""
import json
import sys
import yaml
from jsonschema import Draft4Validator

with open(sys.argv[1]) as stream:
    definitions = json.load(stream)["definitions"]
for obj in definitions.values():
    if obj.get("format") == "int-or-string":
        obj["type"] = ["integer", "string"]
    if "properties" in obj and "additionalProperties" not in obj:
        obj["additionalProperties"] = False
with open(sys.argv[2] if len(sys.argv)>2 else "infra/app/resources.yaml") as stream:
    resources = list(yaml.safe_load_all(stream))
for item in resources:
    group, _, version = item["apiVersion"].rpartition("/")
    kind = item["kind"]
    gvk = dict(group=group, version=version, kind=kind)
    name, = [name for name, spec in definitions.items()
             if gvk in spec.get("x-kubernetes-group-version-kind", [])]
    Draft4Validator({"definitions": definitions, "$ref": "#/definitions/" + name}).validate(item)
    print("OK", kind, item["metadata"]["name"])
assert len(resources) == (14 if len(sys.argv)>2 else 12)
