#!/usr/bin/env python3
"""Trusted R5 release gate. No credentials read on source/package operations."""
import argparse
import hashlib
import io
import json
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import subprocess
import tarfile
import urllib.error
import urllib.parse
import urllib.request
import uuid
from datetime import datetime, timezone, timedelta

TEAM = "team_Uh5rQpSSvJP0ncjAS5Vn2zrM"
PROJECT = "prj_6nBk4IYymYbCLqYbSEplzsPGtORZ"
PROJECT_NAME = "minka-catalog-demo"
SUPABASE_REF = "yzrifpghghdkvsszairu"
MAX_SIZE = 100 * 1024 * 1024
SHA = re.compile(r"[0-9a-f]{40}")
DIGEST = re.compile(r"sha256:[0-9a-f]{64}")
FILE = re.compile(r"[A-Za-z0-9_@.+/-]{1,400}")
HOST = re.compile(r"[a-z0-9][a-z0-9-]{1,100}\.vercel\.app")
DEPLOY_ID = re.compile(r"dpl_[A-Za-z0-9_-]{1,120}")
CANDIDATE_ROOT = "pilots/CAT-18"
FRONTEND = ["public/index.html", "public/app.js", "public/theme.css"]
SCHEMA_SQL = ["supabase/migrations/20261229063118_catalog_items.sql"]
STORAGE_SQL = ["supabase/migrations/20261229063137_catalog_storage.sql"]
INVENTORY = set(FRONTEND + SCHEMA_SQL + STORAGE_SQL + [
    "go.mod", "main.go", "internal/cataloghost/host.go", "internal/catalogkit/service.go",
    "catalog.go", "vercel.json"])
ITEM_ID = re.compile(r"[A-Za-z0-9_-]{1,120}")

class Denied(Exception):
    pass

def require(ok, message):
    if not ok:
        raise Denied(message)

def digest(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()

def utc():
    return datetime.now(timezone.utc).isoformat()

def unique(pairs):
    d = {}
    for k,v in pairs:
        require(k not in d, "duplicate JSON field")
        d[k] = v
    return d

def load(data):
    require(len(data) <= 4 * 1024 * 1024, "overlarge JSON")
    return json.loads(data, object_pairs_hook=unique)

def read_json(path):
    return load(Path(path).read_bytes())

def encoded(data):
    return (json.dumps(data, indent=2, sort_keys=True) + "\n").encode("utf-8")

def write_json(path, data):
    Path(path).write_bytes(encoded(data))

def safe_path(path):
    require(isinstance(path, str) and bool(FILE.fullmatch(path)), "invalid path")
    p = PurePosixPath(path)
    require(not p.is_absolute() and path == p.as_posix() and
            all(c not in ("", ".", "..", ".git", ".vercel", "node_modules") for c in p.parts)
            and not any(c.startswith(".env") or c.casefold().split(".")[0] in ("auth", "credentials") for c in p.parts),
            "forbidden path")
    return path

def git(repo, *args):
    return subprocess.check_output(["git", "-C", str(repo), *args], stderr=subprocess.DEVNULL)

def checked_manifest(raw, expected_digest, source):
    require(DIGEST.fullmatch(expected_digest) and digest(raw) == expected_digest,
            "reviewed manifest digest mismatch")
    m = load(raw)
    fields = {"version","base_sha","source_sha","candidate_root","spec_digest","approval_id",
              "candidate_digest","policy_digest","ci_proof","ci_run","ci_attempt","team",
              "project","supabase_ref","files","frontend_files","migration_files",
              "storage_policy_files","go_package"}
    require(set(m)==fields and m["version"]==2 and type(m["version"]) is int,
            "unexpected review schema")
    require(SHA.fullmatch(source) and m["source_sha"] == source and
            SHA.fullmatch(m["base_sha"]) and m["base_sha"] != source, "source mismatch")
    require((m["team"],m["project"],m["supabase_ref"]) == (TEAM,PROJECT,SUPABASE_REF),
            "target outside isolated allowlist")
    require(all(isinstance(m[k],str) and DIGEST.fullmatch(m[k]) for k in
                ("spec_digest","approval_id","candidate_digest","policy_digest","ci_proof")),
            "review evidence missing")
    require(all(type(m[k]) is int and m[k]>0 for k in ("ci_run","ci_attempt")), "CI identity missing")
    require(m["candidate_root"]==CANDIDATE_ROOT and m["go_package"] == ".", "wrong workload")
    files=m["files"]
    require(isinstance(files,dict) and set(files)==INVENTORY, "exact reviewed inventory required")
    for p,d in files.items():
        safe_path(p)
        require(isinstance(d,str) and DIGEST.fullmatch(d), "file digest missing")
    require(m["frontend_files"]==FRONTEND and m["migration_files"]==SCHEMA_SQL and
            m["storage_policy_files"]==STORAGE_SQL,"reviewed source roles mismatch")
    return m

def source_package(repo, raw, expected_digest, source, out):
    m = checked_manifest(raw, expected_digest, source)
    require(git(repo,"rev-parse","HEAD").decode().strip() == source,"checkout sha mismatch")
    root = m["candidate_root"]
    tree = git(repo,"ls-tree","-r","-z",source,"--",root)
    actual = {}
    for row in tree.split(b"\0"):
        if not row:
            continue
        meta,path = row.split(b"\t",1)
        mode,kind,blob = meta.split()
        p = path.decode("utf-8")
        require(p.startswith(root+"/") and kind == b"blob" and mode == b"100644",
                "symlink, submodule or invalid file")
        rel = safe_path(p[len(root)+1:])
        actual[rel] = blob.decode()
    require(set(actual) == set(m["files"]), "inventory differs from exact reviewed source")
    # Use git blobs of the reviewed commit, not mutable working-tree bytes.
    out = Path(out)
    require(not out.exists(), "output must be new")
    out.mkdir(parents=True)
    total = 0
    try:
        for name, blob in sorted(actual.items()):
            size = int(git(repo,"cat-file","-s",blob))
            require(0 <= size <= MAX_SIZE-total,"source size exceeded")
            data = git(repo,"cat-file","blob",blob)
            total += len(data)
            require(total <= MAX_SIZE and digest(data) == m["files"][name], "source digest mismatch or size exceeded")
            dest = out / name
            dest.parent.mkdir(parents=True,exist_ok=True)
            dest.write_bytes(data)
        return m
    except BaseException:
        shutil.rmtree(out)
        raise

def checked_tree(root):
    root = Path(root)
    require(root.is_dir() and not root.is_symlink(), "prebuilt directory missing")
    require((root/"config.json").is_file() and read_json(root/"config.json").get("version") == 3,
            "Build Output API v3 config missing")
    total = 0
    rows = []
    for p in sorted(root.rglob("*")):
        rel = p.relative_to(root).as_posix()
        safe_path(rel)
        require(not p.is_symlink(), "prebuilt symlink requires independent review")
        if p.is_dir():
            continue
        require(p.is_file(), "unsupported prebuilt file")
        size = p.stat().st_size
        total += size
        require(total <= MAX_SIZE and len(rows) < 18000,"prebuilt size/file limit")
        rows.append((rel,p))
    require(any(p.startswith("functions/") and p.endswith("/.vc-config.json") for p,_ in rows),
            "no generated Go HTTP function in prebuilt output")
    return rows

def seal(root, archive, manifest, source, expected_digest, ci_run):
    m = checked_manifest(Path(manifest).read_bytes(), expected_digest, source)
    require(re.fullmatch(r"[0-9]+",ci_run),"CI run missing")
    archive = Path(archive)
    require(not archive.exists(),"artifact must be new")
    with tarfile.open(archive,"w",format=tarfile.USTAR_FORMAT) as tar:
        for rel,p in checked_tree(root):
            data = p.read_bytes()
            info = tarfile.TarInfo(rel)
            info.size, info.mtime = len(data),0
            info.mode = 0o755 if p.stat().st_mode & 0o111 else 0o644
            tar.addfile(info,io.BytesIO(data))
    return {"version":1,"source_sha":source,"manifest_digest":expected_digest,
            "artifact_digest":digest(archive.read_bytes()),"build_run":ci_run,
            "team":TEAM,"project":PROJECT,"supabase_ref":SUPABASE_REF,"spec_digest":m["spec_digest"]}

def restore(archive, out, receipt, source, manifest_digest, ci_run):
    require(receipt.get("source_sha") == source and receipt.get("manifest_digest")==manifest_digest and
            receipt.get("build_run")==ci_run and (receipt.get("team"),receipt.get("project"),
            receipt.get("supabase_ref")) == (TEAM,PROJECT,SUPABASE_REF),"artifact receipt identity mismatch")
    archive = Path(archive)
    require(DIGEST.fullmatch(receipt["artifact_digest"]) and
            archive.stat().st_size <= MAX_SIZE+32*1024*1024 and digest(archive.read_bytes()) == receipt["artifact_digest"],
            "artifact digest mismatch")
    out = Path(out)
    require(not out.exists(),"output must be new")
    out.mkdir(parents=True)
    total = 0
    seen = set()
    try:
        with tarfile.open(archive,"r:") as tar:
            for entry in tar:
                name = safe_path(entry.name)
                require(entry.isfile() and name not in seen and entry.mode in (0o644,0o755),
                        "unsafe artifact entry")
                seen.add(name)
                total += entry.size
                require(total <= MAX_SIZE and len(seen)<18000,"artifact limit exceeded")
                p = out/name
                p.parent.mkdir(parents=True,exist_ok=True)
                p.write_bytes(tar.extractfile(entry).read())
                p.chmod(entry.mode)
        checked_tree(out)
    except BaseException:
        shutil.rmtree(out)
        raise

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self,*args,**kwargs):
        return None

def request(url, method="GET", headers=None, body=None, limit=2*1024*1024):
    req=urllib.request.Request(url,data=body,headers=headers or {},method=method)
    opener=urllib.request.build_opener(NoRedirect())
    try:
        response=opener.open(req,timeout=25)
    except urllib.error.HTTPError as e:
        response=e
    with response:
        data=response.read(limit+1)
        require(len(data)<=limit, "HTTP response too large")
        return response.status, data, response.headers

def origin(value):
    u = urllib.parse.urlsplit(value)
    require(u.scheme == "https" and HOST.fullmatch(u.netloc) and not u.query and not u.fragment
            and u.path in ("","/"),"not a Vercel deployment URL")
    return "https://"+u.netloc

def verify_deployment(payload, url, build):
    host = urllib.parse.urlsplit(origin(url)).hostname
    require(DEPLOY_ID.fullmatch(payload.get("id","")) and payload.get("projectId")==PROJECT and
            payload.get("url")==host and payload.get("readyState")=="READY",
            "provider project/deployment/state mismatch")
    meta = payload.get("meta",{})
    require(meta.get("minkaSource")==build["source_sha"] and
            meta.get("minkaDigest")==build["artifact_digest"] and
            meta.get("minkaManifest")==build["manifest_digest"] and
            meta.get("minkaSupabase")==SUPABASE_REF,"provider source/digest mapping mismatch")
    # The first deploy needs separate staged-production approval.
    require(payload.get("target") in ("production","staging") and payload.get("aliasAssigned") is False and
            payload.get("readySubstate") == "STAGED", "deployment missing staged/no-promotion evidence")
    return {"deployment_id":payload["id"],"url":origin(url),"target":payload["target"],
            "provider_state":"READY","traffic_promoted":False,"verified_at":utc(),**build}

def inspect(url, build, token):
    host = urllib.parse.urlsplit(origin(url)).hostname
    require((build.get("team"),build.get("project"),build.get("supabase_ref"))==(TEAM,PROJECT,SUPABASE_REF),
            "bad release scope")
    require(token, "Vercel token unavailable")
    code,body,_ = request("https://api.vercel.com/v13/deployments/"+host+"?teamId="+TEAM,
                          headers={"Authorization":"Bearer "+token})
    require(code==200,"Vercel deployment read unavailable")
    return verify_deployment(load(body),url,build)

def login(suffix):
    base="https://"+SUPABASE_REF+".supabase.co"
    key=os.environ.get("CATALOG_SUPABASE_PUBLISHABLE_KEY","")
    email=os.environ.get("CATALOG_TEST_"+suffix+"_EMAIL","")
    password=os.environ.get("CATALOG_TEST_"+suffix+"_PASSWORD","")
    require(key and email and password,"dedicated smoke user configuration missing")
    require(key.startswith("sb_publishable_"),"only publishable Supabase key allowed")
    code, data,_=request(base+"/auth/v1/token?grant_type=password","POST",
                        {"apikey":key,"Content-Type":"application/json"},
                        json.dumps({"email":email,"password":password}).encode())
    require(code==200,"Supabase test-user login failed")
    result=load(data)
    require(result.get("access_token") and result.get("user",{}).get("id"),"missing verified session")
    return result["access_token"], result["user"]["id"]

def smoke(receipt, manifest, call=request, users=None, access_out=None, receipt_out=None):
    base=origin(receipt["url"])
    require(receipt["provider_state"]=="READY" and receipt["traffic_promoted"] is False and
            receipt["team"]==TEAM and receipt["target"] in ("production","staging") and
            (receipt["project"],receipt["supabase_ref"]) == (PROJECT,SUPABASE_REF) and
            DEPLOY_ID.fullmatch(receipt["deployment_id"]) and DIGEST.fullmatch(receipt["artifact_digest"]),
            "unverified provider receipt")
    reviewed=checked_manifest(manifest,receipt["manifest_digest"],receipt["source_sha"])
    require(receipt["spec_digest"]==reviewed["spec_digest"],"reviewed spec mismatch")
    protection=os.environ.get("CATALOG_VERCEL_BYPASS","")
    checks=[]
    def hit(label,path,statuses,method="GET",session=None,body=None,mime=None):
        headers={"Cache-Control":"no-cache","Accept-Encoding":"identity"}
        if protection: headers["x-vercel-protection-bypass"]=protection
        if session: headers["Authorization"]="Bearer "+session[0]
        if mime: headers["Content-Type"]=mime
        code,data,meta=call(base+path,method,headers,body)
        require(code in statuses, label+" unexpected HTTP status "+str(code))
        if session and code<300:
            cache=(meta.get("Cache-Control") or meta.get("cache-control","")).lower()
            require("no-store" in [x.strip() for x in cache.split(",")],
                    label+" private response must not be cached")
        checks.append({"id":label,"status":code,"body_digest":digest(data),"at":utc()})
        return data,meta
    def j(label,path,statuses,verb="GET",user=None,obj=None):
        data,_=hit(label,path,statuses,verb,user,json.dumps(obj).encode() if obj is not None else None,
                    "application/json" if obj is not None else None)
        return load(data)
    def negative(label,path,verb,user=None,obj=None):
        hit(label,path,(403,404) if user else (401,403,404),verb,user,json.dumps(obj).encode() if obj is not None else None,
            "application/json" if obj is not None else None)
    # Bind the bytes actually served before attempting any login or write.
    assets=(("frontend","/","text/html"),("frontend-script","/app.js","text/javascript"),
            ("frontend-style","/theme.css","text/css"))
    for file,(label,path,mime) in zip(FRONTEND,assets,strict=True):
        data,meta=hit(label,path,(200,))
        typ=(meta.get("Content-Type") or meta.get("content-type","")).split(";")[0].strip().lower()
        require(typ==mime and data and digest(data)==reviewed["files"][file],
                label+" differs from reviewed candidate")
    html,_=hit("login-page","/login",(200,))
    require(b'action="/api/session"' in html and b'method="post"' in html and
            b'<script' not in html.lower(), "unexpected login form")
    health,_=hit("ready","/ready",(200,))
    require(load(health).get("status")=="ready", "readiness body mismatch")
    negative("anonymous-list","/api/catalog","GET")
    # No test user credential is read before all public controls above pass.
    a,b=users if users else (login("A"),login("B"))
    require(a[1] != b[1] and a[0]!=b[0],"smoke needs independent owners")
    listing=j("owner-list","/api/catalog",(200,),user=a)
    require(isinstance(listing,list) or isinstance(listing,dict) and isinstance(listing.get("items"),list),
            "catalog list contract mismatch")
    synthetic="Minka smoke "+uuid.uuid4().hex
    obj={"name":synthetic,"description":"Synthetic QA item"}
    negative("anonymous-create","/api/catalog","POST",obj=obj)
    created=j("owner-create","/api/catalog",(200,201),"POST",a,obj)
    item=created.get("id","")
    require(ITEM_ID.fullmatch(item),"catalog ID malformed")
    detail="/api/catalog/"+item
    def assert_item(data,fields):
        require(data=={"id":item,**fields},"unexpected owner item")
    assert_item(created,obj)
    assert_item(j("owner-read",detail,(200,),user=a),obj)
    update={"name":synthetic+" updated","description":"Synthetic QA update"}
    assert_item(j("owner-update",detail,(200,),"PATCH",a,update),update)
    assert_item(j("owner-reload",detail,(200,),user=a),update)
    other=j("other-owner-list","/api/catalog",(200,),user=b)
    visible=other.get("items") if isinstance(other,dict) else other
    require(isinstance(visible,list) and all(isinstance(row,dict) and
            row.get("id") and row.get("id")!=item for row in visible),
            "cross-owner list exposure")
    negative("anonymous-read",detail,"GET")
    negative("other-owner-read",detail,"GET",b)
    negative("other-owner-update",detail,"PATCH",b,{"name":"not authorized","description":"Synthetic rejected update"})
    negative("anonymous-update",detail,"PATCH",obj={"name":"not authorized","description":"Synthetic rejected update"})
    assert_item(j("owner-after-denials",detail,(200,),user=a),update)
    boundary="minka"+uuid.uuid4().hex
    mime="multipart/form-data; boundary="+boundary
    def upload(data):
        return (('--'+boundary+'\r\nContent-Disposition: form-data; name="file"; filename="smoke.txt"\r\n'
                 'Content-Type: text/plain\r\n\r\n').encode()+data+('\r\n--'+boundary+'--\r\n').encode())
    payload=("Minka private smoke "+uuid.uuid4().hex).encode()
    file_path=detail+"/file"
    hit("owner-storage-upload",file_path,(200,201),"POST",a,upload(payload),mime)
    data,meta=hit("owner-storage-fetch",file_path,(200,),session=a)
    require(data==payload,"private storage bytes differ")
    negative("other-owner-storage",file_path,"GET",b)
    negative("anonymous-storage",file_path,"GET")
    other_bytes=upload(b"unapproved synthetic replacement")
    hit("other-owner-upload",file_path,(403,404),"POST",b,other_bytes,mime)
    hit("anonymous-upload",file_path,(401,403,404),"POST",None,other_bytes,mime)
    final,_=hit("owner-storage-after-denials",file_path,(200,),session=a)
    require(final==payload, "rejected writes changed private bytes")
    # Do not delete or retry writes automatically. Synthetic item ID permits
    # operator cleanup under the same scoped review if a test stops.
    report={**receipt,"smoke_contract":"catalog.http.v2","smoke_state":"passed","synthetic_item_id":item,
            "checks":checks,"smoke_finished_at":utc()}
    # Preserve the completed application observation in operator custody
    # even if the subsequent read-only data checks fail. Never re-create an item.
    if receipt_out is not None:
        write_json(receipt_out,report)
    if access_out is not None:
        audit=direct_access(report,(a,b),update,payload,os.environ.get("CATALOG_SUPABASE_PUBLISHABLE_KEY",""),call)
        write_json(access_out,audit)
    return report

def direct_access(report, users, update, payload, key, call=request):
    """Read the new synthetic item through Auth, PostgREST and Storage directly.

    This path cannot write. Never use a Vercel header, an arbitrary origin, a
    privileged key or credential-bearing error text in these checks.
    """
    require(report.get("smoke_contract")=="catalog.http.v2" and report.get("smoke_state")=="passed" and
            (report.get("team"),report.get("project"),report.get("supabase_ref"))==
            (TEAM,PROJECT,SUPABASE_REF), "application smoke required")
    require(isinstance(key,str) and re.fullmatch(r"sb_publishable_[a-zA-Z0-9_-]{12,256}",key),
            "Supabase publishable key required")
    item=report["synthetic_item_id"]
    a,b=users
    require(a[0] and b[0] and a[0]!=b[0] and a[1]!=b[1], "independent users required")
    for value in (item,a[1],b[1]):
        require(isinstance(value,str) and re.fullmatch(
            r"[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}",value), "invalid test identity")
    base="https://"+SUPABASE_REF+".supabase.co"
    events=[]
    def get(label,path,statuses,session=None,public=False):
        headers={"Cache-Control":"no-cache","Accept-Encoding":"identity"}
        if not public:
            headers["apikey"]=key
        if session:
            headers["Authorization"]="Bearer "+session[0]
        status,data,_=call(base+path,"GET",headers,None)
        require(status in statuses,label+" unexpected HTTP status "+str(status))
        events.append({"id":label,"status":status,"at":utc()})
        return data
    for label,user in (("owner-session",a),("other-session",b)):
        identity=load(get(label,"/auth/v1/user",(200,),user))
        require(identity.get("id")==user[1] and identity.get("is_anonymous") is False and
                identity.get("aud")=="authenticated" and identity.get("role")=="authenticated",
                "test identity unavailable")
    # Filter by the one reviewed item ID. A client-side owner predicate
    # would hide an overly permissive policy from the second user.
    row="/rest/v1/catalog_items?select=id,owner_id,name,description&id=eq."+item
    owner=[{"id":item,"owner_id":a[1],**update}]
    require(load(get("owner-row",row,(200,),a))==owner,"stored row differs")
    require(load(get("other-row",row,(200,),b))==[],"row exposed to another account")
    denied=load(get("anonymous-row",row,(401,403)))
    require(denied.get("code")=="42501","expected PostgreSQL privilege denial")
    path="catalog-files/"+a[1]+"/"+item+"/file.txt"
    private="/storage/v1/object/authenticated/"+path
    require(get("owner-file",private,(200,),a)==payload,"stored file differs")
    def denied_file(label,path,user=None):
        data=load(get(label,path,(400,403,404),user,public=user is None))
        # Storage can wrap a typed denial in HTTP 400. A generic 400, an
        # expired session and a failed transport do not demonstrate RLS.
        code=data.get("code") or data.get("error")
        status=str(data.get("statusCode",events[-1]["status"]))
        require((status=="404" and code in ("NoSuchBucket","NoSuchKey","not_found","Not Found")) or
                (status=="403" and code in ("AccessDenied","unauthorized","Forbidden")),
                label+" missing typed denial")
    denied_file("other-file",private,b)
    denied_file("public-file","/storage/v1/object/public/"+path)
    require(load(get("owner-row-repeat",row,(200,),a))==owner,"row no longer available")
    require(get("owner-file-repeat",private,(200,),a)==payload,"file no longer available")
    # Only the opaque receipt digest and object bytes digest leave this
    # function. No owner IDs, auth bodies, application data or error text.
    return {"contract":"catalog.access.v1","smoke_digest":digest(encoded(report)),
            "file_digest":digest(payload),"checks":events,"finished_at":utc()}




def validate_migration(raw, receipt_digest, manifest, manifest_digest, source):
    require(DIGEST.fullmatch(receipt_digest) and digest(raw)==receipt_digest,
            "migration receipt digest mismatch")
    m=checked_manifest(manifest,manifest_digest,source)
    r=load(raw)
    fields={"version","source_sha","manifest_digest","supabase_ref","status","sql_files",
            "rls_verified","storage_private","direct_rls_proof","verified_at"}
    require(set(r)==fields and r["version"]==1 and r["source_sha"]==source and
            r["manifest_digest"]==manifest_digest and r["supabase_ref"]==SUPABASE_REF and
            r["status"]=="verified" and r["rls_verified"] is True and r["storage_private"] is True and
            DIGEST.fullmatch(r["direct_rls_proof"]),"migration/audit identity missing")
    expected={p:m["files"][p] for p in m["migration_files"]+m["storage_policy_files"]}
    require(r["sql_files"]==expected,"migration files differ from reviewed candidate")
    at=datetime.fromisoformat(r["verified_at"])
    age=datetime.now(timezone.utc)-at
    require(timedelta(0)<=age<=timedelta(hours=1),"stale migration verification")
    return r

def preflight(token):
    require(token,"Vercel token unavailable")
    # Fetch exact project and team. Never list/decrypt project environment.
    h={"Authorization":"Bearer "+token}
    ac,body,_=request("https://api.vercel.com/v2/teams/"+TEAM,headers=h)
    require(ac==200,"cannot verify Vercel team")
    team=load(body)
    require(team.get("id")==TEAM and team.get("billing",{}).get("plan")=="hobby",
            "Vercel plan/scope mismatch")
    pc,body,_=request("https://api.vercel.com/v9/projects/"+PROJECT+"?teamId="+TEAM,headers=h)
    require(pc==200,"cannot verify Vercel project")
    project=load(body)
    require(project.get("id")==PROJECT and project.get("accountId")==TEAM and project.get("name")==PROJECT_NAME,
            "Vercel project identity mismatch")
    protection=project.get("ssoProtection")
    require(isinstance(protection,dict) and protection.get("enabled",True) is True and
            protection.get("deploymentType") in ("all","all_except_custom_domains"),
            "deployment protection unavailable")
    require(not project.get("targets",{}).get("production") and not project.get("latestDeployments") and
            not project.get("link"), "nonempty or linked project requires separate review")
    code,body,_=request("https://api.vercel.com/v6/deployments?teamId="+TEAM+
                        "&projectId="+PROJECT+"&limit=1",headers=h)
    require(code==200 and load(body).get("deployments")==[], "cannot confirm a new isolated project")

def main():
    p=argparse.ArgumentParser()
    sub=p.add_subparsers(dest="mode",required=True)
    q=sub.add_parser("source")
    for k in ("repo","manifest","manifest-digest","source","out"): q.add_argument("--"+k,required=True)
    q=sub.add_parser("seal")
    for k in ("root","archive","manifest","manifest-digest","source","run","receipt"): q.add_argument("--"+k,required=True)
    q=sub.add_parser("restore")
    for k in ("archive","out","receipt","source","manifest-digest","run"): q.add_argument("--"+k,required=True)
    q=sub.add_parser("inspect")
    for k in ("url","receipt","out"): q.add_argument("--"+k,required=True)
    q=sub.add_parser("smoke")
    for k in ("receipt","manifest","out"): q.add_argument("--"+k,required=True)
    q.add_argument("--access-out",help="separate direct data access receipt")
    q=sub.add_parser("migration")
    for k in ("manifest","manifest-digest","source","receipt","receipt-digest"): q.add_argument("--"+k,required=True)
    sub.add_parser("preflight")
    a=p.parse_args()
    if a.mode=="source":
        source_package(a.repo,Path(a.manifest).read_bytes(),a.manifest_digest,a.source,a.out)
    elif a.mode=="seal":
        write_json(a.receipt,seal(a.root,a.archive,a.manifest,a.source,a.manifest_digest,a.run))
    elif a.mode=="restore":
        restore(a.archive,a.out,read_json(a.receipt),a.source,a.manifest_digest,a.run)
    elif a.mode=="inspect":
        write_json(a.out,inspect(a.url,read_json(a.receipt),os.environ.get("VERCEL_TOKEN","")))
    elif a.mode=="smoke":
        outputs=[Path(a.out)]
        if a.access_out is not None:
            outputs.append(Path(a.access_out))
        require(len(set(p.resolve() for p in outputs))==len(outputs) and
                all(p.parent.is_dir() and not p.is_symlink() and not p.exists() for p in outputs),
                "fresh distinct receipt paths required")
        smoke(read_json(a.receipt),Path(a.manifest).read_bytes(),access_out=a.access_out,receipt_out=a.out)
    elif a.mode=="migration":
        validate_migration(Path(a.receipt).read_bytes(),a.receipt_digest,
                           Path(a.manifest).read_bytes(),a.manifest_digest,a.source)
    elif a.mode=="preflight":
        preflight(os.environ.get("VERCEL_TOKEN",""))

if __name__=="__main__":
    try:
        main()
    except Denied as e:
        raise SystemExit("catalog release blocked: "+str(e))
    except Exception:
        # Never print server response, credentials, URLs containing a token or stack values.
        raise SystemExit("catalog release blocked: malformed evidence or transport failure")
