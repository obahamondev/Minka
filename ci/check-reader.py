"""Smoke the compiled operator on a disposable, password-only installation.

Only loopback traffic is allowed in the driver. It deliberately never issues
a probe or a sync. The separate Chrome test injects a private test transport.
"""
import argparse
import base64
import http.client
import importlib.util
import json
import os
from pathlib import Path
import re
import secrets
import select
import ssl
import subprocess
import tempfile
import time

source = Path(__file__).resolve().parents[1] / "desktop" / "reader.py"
spec = importlib.util.spec_from_file_location("read_window", source)
reader = importlib.util.module_from_spec(spec)
spec.loader.exec_module(reader)
require = reader.require


def exercise(port, der, password, restricted):
    trust = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
    trust.minimum_version = ssl.TLSVersion.TLSv1_3
    trust.load_verify_locations(cadata=ssl.DER_cert_to_PEM_cert(der))
    c = http.client.HTTPSConnection("127.0.0.1", port, context=trust, timeout=8)
    origin = "https://127.0.0.1:" + str(port)
    cookie = csrf = ""

    def request(path, body=None, status=200):
        nonlocal cookie, csrf
        if c.sock is None:
            c.connect()
        require(c.sock.getpeercert(True) == der and c.sock.version() == "TLSv1.3")
        headers = {"Origin": origin, "Content-Type": "application/json"}
        if cookie:
            headers.update({"Cookie": cookie, "X-CSRF-Token": csrf})
        method = "GET" if body is None else "POST"
        headers["Idempotency-Key"] = secrets.token_hex(10)
        c.request(method, "/api/v1"+path, json.dumps(body) if body is not None else None, headers)
        resp = c.getresponse()
        data = json.loads(resp.read(65536))
        require(resp.status == status)
        if path == "/auth/login":
            cookie = resp.getheader("Set-Cookie").split(";")[0]
            csrf = data["csrf"]
        return data

    try:
        request("/session", status=401)
        actor = request("/auth/login", {"name":"tester","password":password})["user"]["id"]
        if restricted:
            request("/auth/github/start", {}, 403)
            request("/workspaces", {"name":"unexpected"}, 403)
            current = request("/onboarding")
            project = "/workspaces/" + current["workspace"] + "/projects/" + current["project"]
            bindings = request(project+"/tracker/bindings")["bindings"]
            require(len(bindings)==1 and bindings[0]["setup"]["issue_number"] == 9)
            require(not bindings[0]["create_configured"])
            request(project + "/tickets/confirm", {}, 403)
            request(project + "/inbox/x/decision", {}, 403)
            return
        workspace = request("/workspaces", {"name":"Test"})["workspace"]
        project = request("/workspaces/"+workspace+"/projects", {"name":"Catalog"})["project"]
        request("/auth/logout", {})
        request("/session", status=401)
        return {"workspace":workspace, "project":project, "actor":actor, "alias":"one", "revision":1,
                "resource_id":"73", "scope":"example/catalog", "branch":"main", "base_sha":"a"*40}
    finally:
        c.close()


def smoke(root, native):
    reader.ROOT = root
    control = root / "control"
    executable = str(reader.BINARY)
    password = secrets.token_hex(16)
    cmd = [executable, "user", "init", "-name", "tester", "-state", str(control), "-password-stdin"]
    subprocess.run(cmd, input=password.encode(), stdout=subprocess.DEVNULL, check=True, timeout=12)
    p = subprocess.Popen([executable, "serve", "-listen", "127.0.0.1:0", "-state", str(control)],
                         stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, start_new_session=True)
    try:
        require(select.select([p.stdout], [], [], 12)[0])
        match = re.match(rb"Minka console https://127\.0\.0\.1:(\d+) ", p.stdout.readline(1024))
        require(match)
        leaf = ssl.PEM_cert_to_DER_cert((control / "loopback.crt").read_text())
        registration = exercise(int(match[1]), leaf, password, False)
    finally:
        require(reader.stop(p)==0)
    commit = json.loads(subprocess.check_output([executable, "version"]))["commit"]
    request = dict(registration=registration, control=str(control), controller_sha=commit,
                   deadline=int(time.time())+600, owner_id=42, id=551, number=9)
    (root / "request.json").write_text(json.dumps(request))
    req = reader.read_request()
    reader.offline(req)
    folder, until = reader.provision(req)
    fake = bytearray(b"github_" + b"pat_" + b"fixture00")
    if native:
        reader.launch(req, folder, until, fake, check=True)
    else:
        proc = reader.start(req, folder, fake)
        try:
            setup = json.loads(reader.window(proc, folder, commit))
            exercise(int(setup["origin"].split(":")[-1]), base64.b64decode(setup["leaf"]), password, True)
        finally:
            require(reader.stop(proc)==0)
    require(not any(fake))
    require(not (folder / "github-session.ref").exists())
    require((folder / "reader.used").is_file())
    raw = (folder / "http.jsonl").read_bytes()
    require(b"github_" not in raw and password.encode() not in raw)
    report = json.loads(subprocess.check_output([executable, "service-report", "-commit", commit],input=raw))
    print(json.dumps(dict(controller=commit, tls="1.3", profile="synthetic private reader",
                          native_window=native, live_verified=False, provider_reads=0,
                          evidence=report["digest"], credential_file=False)))


if __name__ == "__main__":
    os.umask(0o077)
    p = argparse.ArgumentParser()
    p.add_argument("--operator", type=Path, required=True)
    p.add_argument("--desk", type=Path)
    options = p.parse_args()
    reader.BINARY = options.operator.resolve(strict=True)
    if options.desk:
        reader.DESK = options.desk.resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="minka-reader-") as folder:
        smoke(Path(folder).resolve(), bool(options.desk))
