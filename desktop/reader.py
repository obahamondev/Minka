"""Local operator session. This launcher never connects to a provider."""
import base64
import getpass
import hashlib
import json
import os
from pathlib import Path
import re
import select
import signal
import ssl
import stat
import subprocess
import sys
import tempfile
import time
import warnings

STAGE = "preflight / preparación"


BINARY = Path(__file__).resolve().parent / "minka"
DESK = BINARY.with_name("MinkaDesk")
ROOT = Path.home() / "Library/Application Support/Minka Reader"


def require(ok):
    if not ok:
        raise ValueError("reader precondition")


def private(path, folder=False):
    st = path.lstat()
    require(path.is_absolute() and path.resolve(strict=True) == path)
    require(st.st_uid == os.geteuid() and stat.S_IMODE(st.st_mode) == (0o700 if folder else 0o600))
    require(stat.S_ISDIR(st.st_mode) if folder else stat.S_ISREG(st.st_mode) and st.st_nlink == 1)


def obj(pairs):
    require(len(pairs) == len(dict(pairs)))
    return dict(pairs)


def read_request():
    private(ROOT, True)
    req = ROOT / "request.json"
    private(req)
    require(req.stat().st_size <= 4096)
    with os.fdopen(os.open(req, os.O_RDONLY | os.O_NOFOLLOW), "rb") as f:
        request = json.loads(f.read(4097), object_pairs_hook=obj)
    require(set(request) == {"registration", "control", "owner_id", "id", "number", "controller_sha", "deadline"})
    g = request["registration"]
    require(set(g) == {"workspace", "project", "actor", "alias", "scope", "resource_id", "branch", "base_sha", "revision"})
    require(all(re.fullmatch(r"[A-Za-z0-9]{26}", g[k]) for k in ("workspace", "project", "actor")))
    atom = r"[a-zA-Z0-9][a-zA-Z0-9_.-]{0,99}"
    require(re.fullmatch(atom + "/" + atom, g["scope"]) and re.fullmatch(atom, g["alias"]))
    require(re.fullmatch(atom, g["branch"]) and g["branch"] != "HEAD")
    require(re.fullmatch(r"[1-9][0-9]{0,18}", g["resource_id"]) and re.fullmatch("[0-9a-f]{40}", g["base_sha"]))
    numbers = g["revision"], request["number"], request["id"], request["owner_id"], request["deadline"]
    require(all(type(i) is int and 0 < i < 2**63 for i in numbers))
    control = Path(request["control"])
    private(control, True)
    private(control / "console.sqlite")
    built = json.loads(subprocess.check_output([str(BINARY), "version"], stderr=subprocess.DEVNULL, timeout=10))
    require(built["modified"] is False and built["commit"] == request["controller_sha"])
    require(re.fullmatch("[0-9a-f]{40}", built["commit"]) and request["deadline"] > int(time.time()) + 90)
    return request


def provision(request, folder=None):
    now = int(time.time())
    until = min(now + 1800, request["deadline"])
    require(until > now + 60)
    issue = {k: request[k] for k in ("owner_id", "number", "id")}
    issue.update(issued=now, until=until)
    g = dict(request["registration"])
    g.update(provider="github", repository=g["scope"], read_ref="github-session.ref", github_issue=issue)
    if folder is None:
        folder = Path(tempfile.mkdtemp(dir=ROOT, prefix="read-"))
    private(folder, True)
    with (folder / "bindings.json").open("xb") as f:
        f.write(json.dumps([g], separators=(",", ":")).encode("ascii"))
    private(folder / "bindings.json")
    return folder, until


def offline(request):
    with tempfile.TemporaryDirectory(dir=ROOT, prefix="inspect-") as tmp:
        folder, _ = provision(request, Path(tmp))
        probe = subprocess.check_output(
            [str(BINARY), "access-check", "-tracker-bindings", str(folder), "-reader-control", request["control"]],
            stderr=subprocess.DEVNULL, timeout=15)
        result = json.loads(probe)
        require(result["controller_sha"] == request["controller_sha"] and result["stopped"] is True)
        require(result["live_verified"] is False and result["provider_requests"] == 0)
        require(not (folder / "reader.used").exists())


def reader_input():
    require(sys.stdin.isatty() and sys.stdout.isatty())
    warnings.simplefilter("error", getpass.GetPassWarning)
    value = bytearray(getpass.getpass(
        "Solo el NUEVO lector fine-grained de GitHub · New GitHub reader only → "
    ).encode("ascii"))
    if not re.fullmatch(rb"github_pat_[a-zA-Z0-9_]{9,245}", value):
        value[:] = bytes(len(value))
        raise ValueError("fine-grained reader required")
    return value


def start(request, folder, reader):
    global STAGE
    STAGE = "start / inicio del servicio"
    proc = None
    try:
        proc = subprocess.Popen(
            [str(BINARY), "serve", "-mode", "local", "-listen", "127.0.0.1:0",
             "-state", request["control"], "-tracker-bindings", str(folder), "-github-reader-stdin",
             "-observe", str(folder / "http.jsonl")],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
            start_new_session=True)
        proc.stdin.write(reader)
        proc.stdin.close()
        return proc
    except BaseException:
        if proc is not None:
            stop(proc)
        raise
    finally:
        reader[:] = bytes(len(reader))


def window(process, folder, sha):
    global STAGE
    STAGE = "exclusive access / acceso exclusivo al espacio TEST"
    require(select.select([process.stdout], [], [], 18)[0])
    line = process.stdout.readline(8192)
    handoff = json.loads(line)
    require(set(handoff) == {"origin", "leaf"})
    match = re.fullmatch(r"https://127\.0\.0\.1:([1-9][0-9]{3,4})", handoff["origin"])
    require(match and 1024 <= int(match[1]) <= 65535)
    certificate = base64.b64decode(handoff["leaf"], validate=True)
    STAGE = "TLS 1.3 / certificado local"
    # Use the same clean Go verifier on every Mac. The Python on some
    # builds cannot negotiate TLS 1.3. No global trust exception is needed.
    cert = folder / "loopback.crt"
    with cert.open("x", encoding="ascii") as f:
        f.write(ssl.DER_cert_to_PEM_cert(certificate))
    private(cert)
    checked = subprocess.check_output(
        [str(BINARY), "service-check", "-origin", handoff["origin"], "-commit", sha,
         "-loopback-cert", str(cert)], stderr=subprocess.DEVNULL, timeout=18)
    caps = json.loads(checked)
    require(caps["leaf_digest"] == "sha256:" + hashlib.sha256(certificate).hexdigest())
    require(caps["private_reader"] is True and caps["authentication_configured"] == ["password"])
    require(caps["tracker_writes_configured"] is False and caps["release_authorized"] is False)
    require(caps["verifier_sha"] == caps["ui_commit"] == sha and caps["execution"] == "intake_only")
    require(caps["tls"] == "1.3" and caps["anonymous_session"] == 401)
    with (folder / "preflight.json").open("xb") as f:
        f.write(checked)
    return line


def stop(process):
    if process.poll() is None:
        process.terminate()
    try:
        return process.wait(timeout=10)
    except subprocess.TimeoutExpired:
        process.kill()
        process.wait()
        raise


def launch(request, folder, until, key, check=False):
    global STAGE
    process = start(request, folder, key)
    desk = None
    try:
        handoff = window(process, folder, request["controller_sha"])
        STAGE = "native console / ventana de Minka"
        desk = subprocess.Popen([str(DESK), "--reader-check" if check else "--reader"],
                                stdin=subprocess.PIPE, start_new_session=True)
        desk.stdin.write(handoff)
        desk.stdin.close()
        end = min(until, time.time() + 30) if check else until
        while desk.poll() is None and process.poll() is None and time.time() < end:
            try:
                desk.wait(timeout=0.5)
            except subprocess.TimeoutExpired:
                pass
        if check or time.time() < end - 1:
            require(desk.poll() == 0 and process.poll() is None)
    finally:
        try:
            if desk is not None:
                stop(desk)
        finally:
            require(stop(process) == 0)
    # Seal a local HTTP observation. Provider evidence stays independent.
    STAGE = "local HTTP report / informe HTTP local"
    with (folder / "http.jsonl").open("rb") as f:
        report = subprocess.check_output([str(BINARY), "service-report", "-commit", request["controller_sha"]],
                                         stdin=f, stderr=subprocess.DEVNULL, timeout=15)
    digest = json.loads(report)["digest"]
    require(re.fullmatch("sha256:[0-9a-f]{64}", digest))
    with (folder / "report.json").open("xb") as f:
        f.write(report)
    print("HTTP ·", digest, "·", folder.name)
    if check:
        return
    STAGE = "private receipt / comprobante local"
    g = request["registration"]
    with (folder / "http.jsonl").open("rb") as f:
        access = subprocess.run(
            [str(BINARY), "access-evidence", "-single-reader", "-tracker-bindings", str(folder),
             "-state", request["control"], "-workspace", g["workspace"], "-project", g["project"],
             "-actor", g["actor"], "-digest", digest],
            stdin=f, stderr=subprocess.DEVNULL, stdout=subprocess.PIPE, timeout=15)
    if access.returncode != 0:
        print("No sealed import · Importación sin acreditar. Comprueba el tablero antes de repetir.")
        return
    proof = json.loads(access.stdout)
    require(proof["controller_sha"] == request["controller_sha"] and proof["live_verified"] is False)
    require(proof["window_digest"] == digest and proof["tracker"]["action"] == "read_import")
    require(re.fullmatch("sha256:[a-f0-9]{64}", proof["proof"]))
    checks = proof["tracker"]["single_issue"]
    reference = proof["tracker"]["import_reference"]
    require(re.fullmatch("sha256:[a-f0-9]{64}", reference))
    with (folder / "access.json").open("xb") as f:
        f.write(access.stdout)
    print("Importación / Import ·", reference)
    print("Local ·", proof["proof"])
    for field, label in (
        ("pinned_probe_before_import", "Verificación / Probe"),
        ("same_key_same_ticket_http_200", "Mismo ticket / Replay 200"),
        ("other_key_rejected_http_409", "Duplicado / Conflict 409"),
        ("same_issue_read_after_import", "Relectura / Readback"),
        ("sync_access_unavailable_after_read", "Acceso denegado / Access lost"),
    ):
        print(label, "✓" if checks.get(field) is True else "· pendiente / pending")
    print("Falta cotejar con GitHub · Independent provider confirmation required.")


def interrupted(*_):
    raise KeyboardInterrupt()


def main():
    global STAGE
    os.umask(0o077)
    signal.signal(signal.SIGTERM, interrupted)
    signal.signal(signal.SIGHUP, interrupted)
    require(sys.argv[1:] in ([], ["--check"]))
    STAGE = "local registration / registro y vigencia"
    req = read_request()
    STAGE = "stopped TEST space, owner and scope / cierra TEST y verifica titular y ámbito"
    offline(req)
    g = req["registration"]
    print("GitHub TEST ·", g["scope"], "#" + str(req["number"]), "·", g["branch"], g["base_sha"])
    print("Solo lectura de Metadata, Issues y Contents · One private repository, read only.")
    print("Máximo 30 min · No OAuth, worker, AWS or release.")
    if sys.argv[1:]:
        print("Espacio y ámbito válidos · No login or provider access.")
        return
    print("Continúa solo si el grant está limitado al repositorio indicado y a esos permisos.")
    print("En la ventana de Minka usa tu cuenta local. No pegues el token en la ventana.")
    STAGE = "new read-only token / formato del lector nuevo"
    key = reader_input()
    try:
        STAGE = "private directory / carpeta privada"
        folder, until = provision(req)
        print("Configuración → Revisar → Verificar → Sincronizar → Importar. ⌘Q cierra el lector.")
        launch(req, folder, until, key)
    finally:
        key[:] = bytes(len(key))
        print("Revoca el lector en GitHub · Settings → Developer settings → Fine-grained tokens.")


if __name__ == "__main__":
    try:
        main()
    except (Exception, KeyboardInterrupt):
        print("Stopped · Detenido ·", STAGE, "· No compartas claves.")
        sys.exit(1)
