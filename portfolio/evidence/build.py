"""Build a self-contained, read-only Minka evidence explorer from pinned public inputs."""
import base64
from datetime import datetime
from hashlib import sha256
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
SAMPLE = ROOT / "docs/sample/catalog"
PIN = "07dee294fedbe1abface93ee3295040b29800134"
MANIFEST = "5f9d646fc7e7c051e0d326d44c18f0c4e1aafc3d8b745c0c28b9e62c5f50c27b"
SMOKE = "2ab29864929363b91fc61c4c0826196d4b4fecf10bfbcb81c913a28a4b08be64"
TICKET = "3c7793fcf0987bd6ed1992d7657469a7d7d4d0b03c6b471778a7daa20ed7442f"
CI = "7c1cb3b1c29e0a091422b8b2432c4714ea9d4edb70c1f7c59a3b074d1dc1068d"


def checked(path, digest):
    data = path.read_bytes()
    if sha256(data).hexdigest() != digest:
        raise ValueError("digest mismatch for " + path.name)
    return data.decode("utf-8")


def data_uri(name):
    svg = (ROOT / "assets/brand/svg" / (name + ".svg")).read_bytes()
    return "data:image/svg+xml;base64," + base64.b64encode(svg).decode()


def build():
    manifest_text = checked(SAMPLE / "review-manifest.json", MANIFEST)
    manifest = json.loads(manifest_text)
    files = {"review-manifest.json": manifest_text}
    for name, item in manifest["artifacts"].items():
        if Path(name).name != name or not item["sha256"].startswith("sha256:"):
            raise ValueError("invalid manifest entry")
        text = checked(SAMPLE / name, item["sha256"][7:])
        if len(text.encode()) != item["bytes"]:
            raise ValueError("size mismatch for " + name)
        files[name] = text
    smoke = checked(HERE / "control-smoke.json", SMOKE)
    ci = checked(HERE / "development.json", CI)
    control, run = json.loads(smoke), json.loads(ci)
    ticket = json.loads(checked(ROOT / "testdata/catalog-ticket.json", TICKET))
    if not (ticket["external_key"] == manifest["scope"]["ticket"] == "CAT-17"
            and manifest["status"] == "planned" and len(files) == 11
            and control["manifest"] != "sha256:" + MANIFEST
            and control["operator_commit"] == run["SHA"] == PIN
            and run["Conclusion"] == "success" and run["Run"] == 52452866552
            and run["JobSeconds"] == (datetime.fromisoformat(run["Completed"]) -
                                      datetime.fromisoformat(run["Started"])).total_seconds()):
        raise ValueError("source records do not match the reviewed evidence")
    payload = dict(files=files, smoke=smoke, ci=ci, ticket=ticket,
                   digests={"review-manifest.json": MANIFEST, "control-smoke.json": SMOKE,
                            "development.json": CI},
                   logos={name: data_uri(name) for name in ("mark", "lockup-dark", "lockup-light")})
    data = json.dumps(payload, ensure_ascii=False, separators=(",", ":")).replace("<", "\\u003c")
    scripts = "\n".join((HERE / name).read_text() for name in ("flow.js", "app.js"))
    js_hash = base64.b64encode(sha256(scripts.encode()).digest()).decode()
    css = (HERE / "site.css").read_text()
    return f"""<!doctype html>
<html lang="en" data-theme="dark">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="referrer" content="no-referrer">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; base-uri 'none'; form-action 'none'; object-src 'none'; connect-src 'none'; img-src data:; style-src 'unsafe-inline'; script-src 'sha256-{js_hash}'">
<meta name="description" content="Explore a verified Minka control check and the separate CAT-17 design package. Read-only evidence. No live inference.">
<link rel="icon" href="{data_uri('mark')}">
<title>Minka · Delivery overview</title>
<style>{css}</style>
</head><body>
<noscript>Read-only evidence demo. Enable JavaScript to navigate the offline package.</noscript>
<div id="app"></div><div id="announce" role="status" aria-live="polite" class="sr"></div>
<script id="evidence" type="application/json">{data}</script>
<script>{scripts}</script>
</body></html>
""".encode()


if __name__ == "__main__":
    destination = Path(sys.argv[1]) if len(sys.argv) == 2 else ROOT / "demo-output/index.html"
    destination.parent.mkdir(exist_ok=True, parents=True)
    output = build()
    destination.write_bytes(output)
    print(f"{sha256(output).hexdigest()}  {destination.name}  ({len(output)} bytes)")
