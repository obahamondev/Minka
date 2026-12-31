"""Public synthetic fixture only. No user input, cloud tokens, registry pushes or release."""
import datetime as dt
import hashlib
import io
import json
import os
from pathlib import Path
import platform
import re
import subprocess
import sys
import tarfile

BASE = "15fd3c91fe4fd9970d422fbe196534cce5c68b3e"
SOURCE = "399f035bc3ebbb8cf2fb20af751152f077050cfd"
ARCHIVE = "24d27d640fec5948fb05a90cc7ecf17fb4d3f67017f98194df8c3a5e52be8fcc"
MANIFEST = "dd24848b8d0486576f907f32d530b1ed749f95b701ce823b09711064947de609"
CONFIG = "f25f2d4692fed63a80d679e0692945e763a955220d63fcaad754e8df9c9e54d4"
LAYER = "18559e5bc86e588be155f2762261053c5f27d2958cb8e3a944ae541b8c7dace8"
EXE = "70fc48c5698e321fca996dbcda3f54b8ef17c47c9754b3478cc212a5f29a00d1"
CLIENT = "df82f510f0b0ef32b877d8f796492b3116edba5b8085252bcccac8973278c5ed"
TRIVY = "fd74c0251b136a68532f1cdbe38c3a52c2da1b4f11b0b81f643babfbc36ca595"
TRIVY_NAME = "trivy_0.77.0_Linux-ARM64.tar.gz"
FEEDS = ("ghcr.io/aquasecurity/trivy-db:2", "docker.io/aquasec/trivy-db:2")
EXPECTED = (b"GET /pulse 200 682c055ddf7d0afe32b7b2646e1635ab3c83f65884a37aecdc8549e7031a3417\n"
            b"POST /pulse 405 e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855\n"
            b"GET /pulse/missing 404 b16e15764b8bc06c5c3f9f19bc8b99fa48e7894aa5a6ccdad65da49bbf564793\n")
UTC = dt.timezone.utc


def require(ok, label):
    if not ok:
        raise RuntimeError(label)


def hosted(env):
    fields = {"GITHUB_REPOSITORY": "obahamondev/Minka", "GITHUB_EVENT_NAME": "push",
              "GITHUB_ACTIONS": "true", "RUNNER_ENVIRONMENT": "github-hosted",
              "GITHUB_REF": "refs/heads/codex/qualify-lab1-r2-dd24848b", "GITHUB_RUN_ATTEMPT": "1"}
    require(all(env.get(k) == v for k, v in fields.items()), "job context")
    require(re.fullmatch("[0-9a-f]{40}", env["GITHUB_SHA"]) and
            re.fullmatch("[1-9][0-9]+", env["GITHUB_RUN_ID"]), "job identity")
    require(platform.system() == "Linux" and platform.machine() == "aarch64", "native ARM64")


def run(*args, timeout=70):
    return subprocess.run(args, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                          check=True, timeout=timeout, env={"PATH": "/usr/bin:/bin", "LANG": "C",
                          "HOME": os.environ["HOME"]}).stdout


def sha(data):
    return hashlib.sha256(data).hexdigest()


def pin(path, value):
    p = Path(path)
    require(p.is_file() and not p.is_symlink() and p.stat().st_size > 0, "regular file")
    h = hashlib.sha256()
    with p.open("rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    require(h.hexdigest() == value, "content digest")


def source_gate():
    pin("service.tar", ARCHIVE)
    pin("smoke", CLIENT)
    with tarfile.open("service.tar", "r:") as ar:
        def part(name):
            return ar.extractfile(name).read()
        def blob(desc, expected):
            data = part("blobs/sha256/" + expected)
            require(sha(data) == expected and desc["size"] == len(data) and
                    desc["digest"] == "sha256:" + expected, "OCI identity")
            return data
        entry, = json.loads(part("index.json"))["manifests"]
        manifest = json.loads(blob(entry, MANIFEST))
        conf = json.loads(blob(manifest["config"], CONFIG))
        layer, = manifest["layers"]
        with tarfile.open(fileobj=io.BytesIO(blob(layer, LAYER)), mode="r:") as fs:
            require(fs.getnames() == ["service"] and sha(fs.extractfile("service").read()) == EXE, "rootfs")
        c = conf["config"]
        labels = c["Labels"]
        require(conf["os"] == "linux" and conf["architecture"] == "arm64" and
                c["User"] == "65532:65532" and c["Entrypoint"] == ["/service"] and not c.get("Cmd") and
                labels["org.opencontainers.image.revision"] == SOURCE and
                labels["io.minka.health-path"] == "/pulse" and labels["io.minka.purpose"] == "http-service", "service")


def db_state(root, now):
    p = Path(root) / "db"
    raw = json.loads((p / "metadata.json").read_bytes())
    start, end = [dt.datetime.fromisoformat(raw[k].replace("Z", "+00:00")) for k in ("UpdatedAt", "NextUpdate")]
    require(raw["Version"] == 2 and start <= now < end and
            now - start < dt.timedelta(hours=24), "database time")
    f = p / "trivy.db"
    require(f.is_file() and not f.is_symlink() and f.stat().st_size > 0, "database file")
    with f.open("rb") as fp:
        return dict(version=2, updated=start.isoformat(), next_update=end.isoformat(),
                    sha256=hashlib.file_digest(fp, "sha256").hexdigest())


def corroborate(now):
    a, b = (db_state(f"cache{i}", now) for i in range(2))
    require(a == b, "different database snapshots")
    return a


def summary(report, cdx):
    require(report["SchemaVersion"] == 2 and report["ArtifactType"] == "container_image" and
            report["Metadata"]["ImageID"] == "sha256:" + CONFIG and cdx["bomFormat"] == "CycloneDX", "scan identity")
    results = report["Results"]
    packages = [p for r in results if r.get("Type") == "gobinary" and
                r["Target"].lstrip("/") == "service" for p in r.get("Packages", [])]
    require(packages and any(p["Name"] == "stdlib" and p["Version"].lstrip("v") == "1.26.12"
                             for p in packages), "Go inventory missing")
    findings = [v for r in results for v in r.get("Vulnerabilities", [])]
    require(not any(r.get("Secrets") for r in results) and
            all(v["Severity"] in {"LOW", "MEDIUM"} for v in findings), "scan gate")
    # This single-file, standard-library-only image must have no unexpected
    # dependencies. Never export raw reports, DB bytes or arbitrary scanner text.
    components = cdx["components"]
    require(any(c["name"] == "stdlib" and c.get("version", "").lstrip("v") == "1.26.12"
                for c in components), "SBOM coverage")
    require(all(p["Name"] == "stdlib" and p["Version"].lstrip("v") == "1.26.12" for p in packages),
            "unexpected dependency")
    require(not any(r.get("Packages") for r in results if
                    r.get("Type") != "gobinary" or r["Target"].lstrip("/") != "service"), "other software")
    require(all(c["name"] in {"service", "/service", "stdlib"} for c in components)
            and sum(c["name"] == "stdlib" for c in components) == 1, "SBOM drift")
    supplied = next(c for c in components if c["name"] == "stdlib")
    name, version = supplied["name"], supplied["version"].lstrip("v")
    require(name == packages[0]["Name"] and version == packages[0]["Version"].lstrip("v"), "SBOM disagreement")
    return {"go_packages": len(packages), "components": len(components), "high_critical": 0,
            "secret_matches": 0, "lower_severity": len(findings), "review_pending": True,
            "normalized_inventory": public_inventory(name, version)}


def scan():
    run("curl", "--disable", "--proto", "=https", "--proto-redir", "=https",
        "--fail", "--silent", "--location", "--max-redirs", "4", "--max-time", "120",
        "--output", TRIVY_NAME, "https://github.com/aquasecurity/trivy/releases/download/v0.77.0/" + TRIVY_NAME,
        timeout=130)
    pin(TRIVY_NAME, TRIVY)
    with tarfile.open(TRIVY_NAME, "r:gz") as archive:
        item = archive.getmember("trivy")
        require(item.isfile(), "scanner")
        with open("trivy", "xb") as out:
            out.write(archive.extractfile(item).read())
    os.chmod("trivy", 0o500)
    def trivy(i, *flags):
        run("./trivy", "--cache-dir", "cache"+str(i), "image", "--disable-telemetry",
            "--skip-version-check", "--no-progress", *flags, timeout=150)
    for i, repo in enumerate(FEEDS):
        trivy(i, "--db-repository", repo, "--download-db-only")
    stamp = corroborate(dt.datetime.now(UTC))
    offline = ("--skip-db-update", "--skip-java-db-update", "--skip-vex-repo-update", "--offline-scan",
               "--input", "service.tar")
    trivy(0, *offline, "--scanners", "vuln,secret", "--list-all-pkgs", "--format", "json", "--output", "private.json")
    trivy(0, *offline, "--format", "cyclonedx", "--output", "service.cdx.json")
    require(stamp == corroborate(dt.datetime.now(UTC)), "database drift")
    pin("service.tar", ARCHIVE)
    raw = Path("service.cdx.json").read_bytes()
    checks = summary(json.loads(Path("private.json").read_bytes()), json.loads(raw))
    return dict(tool="Trivy 0.77.0", archive=TRIVY, scanner=sha(Path("trivy").read_bytes()),
                feeds=FEEDS, db=stamp, cdx_sha256=sha(raw), **checks)

def container_policy(obj, image, network, path):
    h = obj["HostConfig"]
    require(obj["Image"] == image and obj["Path"] == path and
            obj["Config"]["User"] == "65532:65532" and not obj.get("Args") and not obj["Mounts"] and
            h["NetworkMode"] == network and h["IpcMode"] == "none" and not h["Privileged"] and
            h["ReadonlyRootfs"] and h["RestartPolicy"]["Name"] == "no" and h["PidsLimit"] == 48 and
            (h["Memory"], h["MemorySwap"], h["NanoCpus"]) == (134217728, 134217728, 1000000000) and
            not h.get("PortBindings") and not h.get("Binds") and h["CapDrop"] == ["ALL"] and not h.get("CapAdd") and
            not h.get("Devices") and h["SecurityOpt"] == ["no-new-privileges=true"], "container policy")


def docker(*cmd, timeout=25):
    return run("docker", "--host=unix:///var/run/docker.sock", *cmd, timeout=timeout)


def inspect(cid):
    obj, = json.loads(docker("inspect", cid))
    require(obj["Id"] == cid, "container id")
    return obj


def stopped(cid):
    info = inspect(cid)
    state = info["State"]
    require(not state["Running"] and not state["OOMKilled"] and state["Status"] == "exited" and
            state["ExitCode"] == 0 and info["RestartCount"] == 0, "termination")


def smoke():
    data = json.loads(docker("info", "--format", "{{json .}}"))
    require(data["OSType"] == "linux" and data["Architecture"] in {"aarch64", "arm64"} and
            data["CgroupVersion"] == "2" and data["MemoryLimit"] and data["SwapLimit"] and
            data["PidsLimit"] and data["CpuCfsQuota"] and
            any("seccomp" in o and "unconfined" not in o for o in data["SecurityOptions"]), "isolation unavailable")
    source_gate()
    ids = []
    service = "sha256:"+CONFIG
    flags = ["--pull=never", "--ipc=none", "--read-only", "--cap-drop=ALL",
             "--security-opt=no-new-privileges=true", "--pids-limit=48", "--cpus=1",
             "--memory=128m", "--memory-swap=128m", "--user=65532:65532", "--restart=no"]
    def make(image, network, path, *args):
        cid = docker("create", *flags, "--network="+network, image, *args).decode().strip()
        require(re.fullmatch("[a-f0-9]{64}", cid), "new container")
        ids.append(cid)
        container_policy(inspect(cid), image, network, path)
        return cid
    try:
        docker("load", "--input", "service.tar")
        image, = json.loads(docker("image", "inspect", service))
        require(image["Id"] == service and image["Os"] == "linux" and image["Architecture"] == "arm64"
                and image["Config"]["Entrypoint"] == ["/service"] and not image["Config"].get("Cmd"), "loaded image")
        # Create an isolated scratch probe locally. No bind mounts or registry.
        with tarfile.open("probe.tar", "x:", format=tarfile.USTAR_FORMAT) as tar:
            src = Path("smoke").read_bytes()
            require(sha(src) == CLIENT, "probe drift")
            file = tarfile.TarInfo("probe")
            file.size, file.mode = len(src), 0o555
            tar.addfile(file, io.BytesIO(src))
        scratch = docker("import", "probe.tar").decode().strip()
        require(re.fullmatch("sha256:[a-f0-9]{64}", scratch) and scratch != service, "probe image")
        cid = make(service, "none", "/service")
        docker("start", cid)
        require(not docker("port", cid).strip(), "public port")
        for attempt in range(3):
            try:
                docker("exec", cid, "/service", "check", timeout=6)
                break
            except subprocess.CalledProcessError:
                if attempt == 2 or not inspect(cid)["State"]["Running"]:
                    raise
        pid = make(scratch, "container:"+cid, "/probe", "/probe")
        response = docker("start", "-a", pid, timeout=12)
        require(response == EXPECTED, "HTTP observations")
        stopped(pid)
        docker("stop", "--time=6", cid, timeout=12)
        stopped(cid)
    finally:
        # Only this job's containers, within a single disposable hosted VM.
        if ids:
            docker("rm", "--force", *reversed(ids))
    return {"network": "none", "self_check": True, "requests": EXPECTED.decode().splitlines(),
            "probe": CLIENT, "probe_archive": sha(Path("probe.tar").read_bytes()),
            "stopped": True, "restart_count": 0, "exited": 0, "oom": False}


def public_inventory(name, version):
    # Only after exact allowlist validation in summary(). No scanner free text.
    def digest(val):
        return [{"alg": "SHA-256", "content": val}]
    return {"bomFormat": "CycloneDX", "specVersion": "1.6", "version": 1,
            "metadata": {"component": {"type": "container", "bom-ref": "image", "name": "service",
                                       "version": SOURCE, "hashes": digest(MANIFEST)}},
            "components": [{"type": "file", "bom-ref": "binary", "name": "/service", "hashes": digest(EXE)},
                           {"type": "library", "bom-ref": "stdlib", "name": name, "version": version,
                            "purl": "pkg:golang/"+name+"@"+version}],
            "dependencies": [{"ref": "image", "dependsOn": ["binary"]},
                             {"ref": "binary", "dependsOn": ["stdlib"]}, {"ref": "stdlib", "dependsOn": []}]}


def main():
    require(len(sys.argv) == 2, "no targets")
    hosted(os.environ)
    os.umask(0o077)
    work = Path(sys.argv[1])
    require(work.is_absolute() and work.resolve() == work and work.is_dir()
            and {p.name for p in work.iterdir()} == {"service.tar", "smoke"}, "temporary workspace")
    os.chdir(work)
    source_gate()
    print("exact LAB-1 r2 synthetic SERVICE bytes confirmed", flush=True)
    result = scan()
    print("verified scanner pin and matching current DBs, inventory and policy checked", flush=True)
    observations = smoke()
    require(corroborate(dt.datetime.now(UTC)) == result["db"], "expired proof")
    receipt = dict(schema="minka.lab1.r2.hosted.evidence.v1", base=BASE, harness=os.environ["GITHUB_SHA"],
                   run=int(os.environ["GITHUB_RUN_ID"]), attempt=1, synthetic=True, fixture="LAB-1 r2 ready",
                   candidate=SOURCE, rebuilds=2, archive=ARCHIVE, manifest=MANIFEST, config=CONFIG, executable=EXE,
                   scan=result, service=observations,
                   release_authorized=False, cloud_authorized=False, controller_qualified=False)
    print("LAB1_R2_PUBLIC_RESULT="+json.dumps(receipt, separators=(",", ":"), sort_keys=True))


if __name__ == "__main__":
    try:
        main()
    except Exception as err:
        # Avoid leaking subprocess details, stdout, credentials or paths.
        label = str(err) if type(err) is RuntimeError else type(err).__name__
        print("LAB1_R2_BLOCKED="+label, file=sys.stderr)
        sys.exit(1)
