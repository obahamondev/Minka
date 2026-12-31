"""Offline gate tests only: never contact Vercel/Supabase."""
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import subprocess
import tarfile
import io
import urllib.parse

spec=importlib.util.spec_from_file_location("release",Path(__file__).with_name("catalog-release.py"))
r=importlib.util.module_from_spec(spec)
spec.loader.exec_module(r)
SOURCE="1"*40
D=r.digest(b"approved")

def manifest(files, root=r.CANDIDATE_ROOT):
    return {"version":2,"source_sha":SOURCE,"candidate_root":root,"spec_digest":D,
            "base_sha":"2"*40,"candidate_digest":D,"policy_digest":D,
            "ci_proof":D,"ci_run":41,"ci_attempt":1,"approval_id":D,"team":r.TEAM,"project":r.PROJECT,
            "supabase_ref":r.SUPABASE_REF,"files":{p:r.digest(v) for p,v in files.items()},
            "frontend_files":r.FRONTEND,"migration_files":r.SCHEMA_SQL,
            "storage_policy_files":r.STORAGE_SQL,"go_package":"."}
def raw(m): return json.dumps(m).encode()
FILES={path:("synthetic file "+path).encode() for path in r.INVENTORY}
class Gate(unittest.TestCase):
    def test_manifest_rejects_wrong_target_or_digest(self):
        m=manifest(FILES)
        r.checked_manifest(raw(m),r.digest(raw(m)),SOURCE)
        for k,v in (("team","wrong"),("project","wrong"),("supabase_ref","unrelated"),("source_sha","2"*40),
                    ("ci_attempt",0),("approval_id","review"),("storage_policy_files",r.SCHEMA_SQL),
                    ("candidate_root","../other"),("candidate_root","pilots/OTHER")):
            changed=dict(m,**{k:v})
            with self.assertRaises(r.Denied): r.checked_manifest(raw(changed),r.digest(raw(changed)),SOURCE)
        with self.assertRaises(r.Denied):r.checked_manifest(raw(m),D,SOURCE)

    def test_git_blob_inventory_not_mutable_worktree(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo=Path(tmp)/"repo"; repo.mkdir()
            subprocess.run(["git","init","-q",repo],check=True)
            for p,data in FILES.items():
                f=repo/"pilots/CAT-18"/p; f.parent.mkdir(parents=True,exist_ok=True); f.write_bytes(data)
            subprocess.run(["git","-C",repo,"add","."],check=True)
            subprocess.run(["git","-C",repo,"-c","user.name=Fixture","-c","user.email=fixture@example.invalid",
                            "commit","-qm","fixture"],check=True)
            sha=r.git(repo,"rev-parse","HEAD").decode().strip()
            m=dict(manifest(FILES),source_sha=sha)
            (repo/"pilots/CAT-18/main.go").write_text("mutated")
            out=Path(tmp)/"out"
            r.source_package(repo,raw(m),r.digest(raw(m)),sha,out)
            self.assertEqual((out/"main.go").read_bytes(),FILES["main.go"])
            del m["files"]["main.go"]
            with self.assertRaises(r.Denied):r.source_package(repo,raw(m),r.digest(raw(m)),sha,Path(tmp)/"bad")
    def test_output_roundtrip_and_tamper(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp)/"output"; (root/"functions/app.func").mkdir(parents=True)
            (root/"config.json").write_text('{"version":3}')
            (root/"functions/app.func/.vc-config.json").write_text('{"runtime":"go"}')
            (root/"functions/app.func/main").write_text("synthetic")
            mf=Path(tmp)/"manifest"; data=raw(manifest(FILES)); mf.write_bytes(data)
            archive=Path(tmp)/"archive.tar"; md=r.digest(data)
            receipt=r.seal(root,archive,mf,SOURCE,md,"123")
            out=Path(tmp)/"out"
            r.restore(archive,out,receipt,SOURCE,md,"123")
            self.assertEqual((out/"functions/app.func/main").read_text(),"synthetic")
            archive.write_bytes(archive.read_bytes()+b"tampered")
            with self.assertRaises(r.Denied):r.restore(archive,Path(tmp)/"bad",receipt,SOURCE,md,"123")
    def test_tar_extraction_traversal(self):
        with tempfile.TemporaryDirectory() as tmp:
            archive=Path(tmp)/"attack.tar"
            with tarfile.open(archive,"w") as tar:
                i=tarfile.TarInfo("../escape");i.size=1;tar.addfile(i,io.BytesIO(b"x"))
            receipt={"source_sha":SOURCE,"manifest_digest":D,"build_run":"123","team":r.TEAM,
                     "project":r.PROJECT,"supabase_ref":r.SUPABASE_REF,"artifact_digest":r.digest(archive.read_bytes())}
            with self.assertRaises(r.Denied):r.restore(archive,Path(tmp)/"bad",receipt,SOURCE,D,"123")
            self.assertFalse((Path(tmp)/"escape").exists())
    def test_provider_scope_and_staging(self):
        b={"source_sha":SOURCE,"artifact_digest":D,"manifest_digest":D,"team":r.TEAM,"project":r.PROJECT,
           "supabase_ref":r.SUPABASE_REF}
        d={"id":"dpl_test","projectId":r.PROJECT,"url":"minka-demo.vercel.app","readyState":"READY",
           "target":"production","aliasAssigned":False,"readySubstate":"STAGED",
           "meta":{"minkaSource":SOURCE,"minkaDigest":D,"minkaManifest":D,"minkaSupabase":r.SUPABASE_REF}}
        self.assertFalse(r.verify_deployment(d,"https://minka-demo.vercel.app",b)["traffic_promoted"])
        for k,v in (("readyState","BUILDING"),("projectId","wrong"),("aliasAssigned",True),("readySubstate","PROMOTED")):
            with self.assertRaises(r.Denied):r.verify_deployment(dict(d,**{k:v}),"https://minka-demo.vercel.app",b)
        with self.assertRaises(r.Denied):r.verify_deployment(d,"https://evil.invalid",b)
    def test_smoke_requires_negative_denial_and_persisted_bytes(self):
        assets={"public/index.html":b"<html>catalog</html>","public/app.js":b"main()",
                "public/theme.css":b"html {color:#111}"}
        mf=raw(manifest({**FILES,**assets}))
        b={"url":"https://minka-demo.vercel.app","team":r.TEAM,"target":"production","provider_state":"READY",
           "traffic_promoted":False,"project":r.PROJECT,"supabase_ref":r.SUPABASE_REF,"deployment_id":"dpl_fixture",
           "source_sha":SOURCE,"artifact_digest":D,"manifest_digest":r.digest(mf),"spec_digest":D}
        state={"file":b""}
        private={"Cache-Control":"private, no-store"}
        def fixture(url,method,headers,body):
            path=urllib.parse.urlsplit(url).path
            user=headers.get("Authorization")
            if path=="/":return 200,assets["public/index.html"],{"Content-Type":"text/html"}
            if path=="/app.js":return 200,assets["public/app.js"],{"Content-Type":"text/javascript"}
            if path=="/theme.css":return 200,assets["public/theme.css"],{"Content-Type":"text/css"}
            if path=="/login":return 200,b'<form method="post" action="/api/session">',{}
            if path=="/ready":return 200,b'{"status":"ready"}',{}
            if method=="PATCH" and not json.loads(body).get("description"):return 400,b"",{}
            if path=="/api/catalog" and method=="GET" and user=="Bearer owner-b":
                return 200,b'{"items":[]}',private
            if user!="Bearer owner-a":return 403,b"",{}
            if path=="/api/catalog":
                if method=="GET":return 200,b'{"items":[]}',private
                state["row"]={"id":"item-a",**json.loads(body)}
                return 201,raw(state["row"]),private
            if path=="/api/catalog/item-a/file":
                if method=="POST":
                    state["file"]=body.split(b"\r\n\r\n",1)[1].split(b"\r\n--",1)[0]
                    return 201,b"",private
                return 200,state["file"],private
            if method=="PATCH":state["row"].update(json.loads(body))
            return 200,raw(state["row"]),private
        users=(("owner-a","a"),("owner-b","b"))
        result=r.smoke(b,mf,fixture,users)
        self.assertEqual(result["smoke_contract"],"catalog.http.v2")
        self.assertEqual(result["smoke_state"],"passed")
        self.assertEqual(len(result["checks"]),25)
        self.assertNotIn(b"Bearer",raw(result))
        for c in result["checks"]:
            self.assertEqual(set(c),{"id","body_digest","at","status"})
        def broken(mode):
            def call(url,method,headers,body):
                user=headers.get("Authorization")
                if mode=="frontend" and url.endswith("/app.js"):
                    return 200,b"stale bytes",{"Content-Type":"text/javascript"}
                if mode=="login" and user=="Bearer owner-b":return 401,b"",{}
                if mode=="read" and user=="Bearer owner-b" and method=="GET" and url.endswith("/item-a"):
                    return 200,b'{}',private
                if mode=="cache" and user=="Bearer owner-a":return 200,b'{"items":[]}',{}
                if mode=="anonymous" and user is None and url.endswith("/api/catalog"):return 200,b'[]',{}
                if mode=="field" and user=="Bearer owner-a" and method=="PATCH":
                    state["row"].update(json.loads(body));state["row"]["description"]="other"
                    return 200,raw(state["row"]),private
                if method=="POST" and url.endswith("/file") and user!="Bearer owner-a":
                    if mode=="overwrite": return 201,b"",private
                    if mode=="altered": state["file"]=b"file changed despite denial"
                return fixture(url,method,headers,body)
            return call
        for mode in ("frontend","login","read","cache","anonymous","field","overwrite","altered"):
            with self.subTest(mode=mode),self.assertRaises(r.Denied):
                r.smoke(b,mf,broken(mode),users)
        # A failed read audit preserves the one application observation locally.
        # No second application POST and no successful access receipt.
        with tempfile.TemporaryDirectory() as folder:
            web=Path(folder)/"receipt.json"
            audit=Path(folder)/"access.json"
            def stop(report,pair,update,payload,key,call):
                self.assertEqual(web.read_bytes(),r.encoded(report))
                self.assertEqual((pair,update["name"],payload,call),(users,state["row"]["name"],state["file"],fixture))
                raise r.Denied("read failed")
            with patch.object(r,"direct_access",side_effect=stop) as check,self.assertRaises(r.Denied):
                r.smoke(b,mf,fixture,users,access_out=audit,receipt_out=web)
            self.assertEqual(check.call_count,1)
            self.assertFalse(audit.exists())
        # No credentials or requests before the inventory matches.
        def forbidden(*args):self.fail("network request before review")
        with self.assertRaises(r.Denied):r.smoke(b,mf+b"\n",forbidden,users)


    def test_direct_catalog_read_audit(self):
        # Synthetic HTTP responses only. No provider login or hosting calls.
        key="sb_publishable_test_fixture_12345"
        first="11111111-1111-4111-8111-111111111111"
        second="22222222-2222-4222-8222-222222222222"
        item="33333333-3333-4333-8333-333333333333"
        users=(("test-owner-a",first),("test-owner-b",second))
        report={"team":r.TEAM,"project":r.PROJECT,"supabase_ref":r.SUPABASE_REF,
                "smoke_contract":"catalog.http.v2","smoke_state":"passed","synthetic_item_id":item}
        update={"name":"Unlogged QA record","description":"Synthetic item only"}
        record={"id":item,"owner_id":first,**update}
        payload=b"unlogged QA object"
        def responses(fault=None):
            def call(url,method,headers,data):
                u=urllib.parse.urlsplit(url)
                self.assertEqual((u.scheme,u.netloc,method,data),("https",r.SUPABASE_REF+".supabase.co","GET",None))
                self.assertNotIn("x-vercel-protection-bypass",headers)
                if u.path.startswith("/storage/v1/object/public/"):
                    self.assertNotIn("Authorization",headers)
                    self.assertNotIn("apikey",headers)
                    if fault=="public":return 200,payload,{}
                    return 400,b'{"statusCode":"404","error":"NoSuchBucket"}',{}
                self.assertEqual(headers["apikey"],key)
                user=headers.get("Authorization")
                if u.path=="/auth/v1/user":
                    return 200,raw({"id":first if user=="Bearer test-owner-a" else second,
                                    "is_anonymous":fault=="guest","role":"authenticated","aud":"authenticated"}),{}
                if u.path=="/rest/v1/catalog_items":
                    self.assertEqual(urllib.parse.parse_qs(u.query),
                                     {"id":["eq."+item],"select":["id,owner_id,name,description"]})
                    if not user:return (401,b'{"code":"bad-key"}',{}) if fault=="invalid" else (403,b'{"code":"42501"}',{})
                    if user=="Bearer test-owner-b" and fault!="row":return 200,b'[]',{}
                    return 200,raw([{**record,"owner_id":second}] if fault=="owner" else [record]),{}
                self.assertEqual(u.path,"/storage/v1/object/authenticated/catalog-files/"+first+"/"+item+"/file.txt")
                if user=="Bearer test-owner-b":
                    if fault=="file":return 200,payload,{}
                    if fault=="unknown":return 400,b'{"code":"other"}',{}
                    if fault=="session":return 401,b'{"error":"expired"}',{}
                    return 404,b'{"code":"NoSuchKey"}',{}
                return 200,b"changed" if fault=="bytes" else payload,{}
            return call
        receipt=r.direct_access(report,users,update,payload,key,responses())
        self.assertEqual(receipt["smoke_digest"],r.digest(r.encoded(report)))
        self.assertEqual(receipt["file_digest"],r.digest(payload))
        self.assertEqual(len(receipt["checks"]),10)
        for value in [first,second,item,key,"test-owner","Unlogged QA","unlogged QA"]:
            self.assertNotIn(value,r.encoded(receipt).decode())
        for fault in ("public","guest","owner","row","file","invalid","unknown","session","bytes"):
            with self.subTest(fault=fault),self.assertRaises(r.Denied):
                r.direct_access(report,users,update,payload,key,responses(fault))
        def forbidden(*args): self.fail("unexpected direct read")
        for m,u,k in (({**report,"supabase_ref":"another"},users,key),(report,(users[0],users[0]),key),
                      (report,users,"unexpected-format"),({**report,"synthetic_item_id":"invalid/id"},users,key)):
            with self.assertRaises(r.Denied):r.direct_access(m,u,update,payload,k,forbidden)

if __name__=="__main__":unittest.main()
