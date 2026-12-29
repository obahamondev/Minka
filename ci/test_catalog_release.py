"""Offline gate tests only: never contact Vercel/Supabase."""
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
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
        b={"url":"https://minka-demo.vercel.app","team":r.TEAM,"target":"production","provider_state":"READY","traffic_promoted":False,
           "project":r.PROJECT,"supabase_ref":r.SUPABASE_REF}
        state={"name":"","file":b""}
        def fixture(url,method,headers,body):
            path=urllib.parse.urlsplit(url).path
            user=headers.get("Authorization")
            if path=="/":return 200,b"<html>catalog</html>",{"Content-Type":"text/html"}
            if path=="/ready":return 200,b'{"status":"ready"}',{}
            if method=="PATCH" and not json.loads(body).get("description"):return 400,b"",{}
            if path=="/api/catalog" and method=="GET" and user=="Bearer owner-b":
                return 200,b'{"items":[]}',{}
            if user!="Bearer owner-a":return 403,b"",{}
            if path=="/api/catalog":
                if method=="GET":return 200,b'{"items":[]}',{}
                state["name"]=json.loads(body)["name"];return 201,b'{"id":"item-a"}',{}
            if path=="/api/catalog/item-a/file":
                if method=="POST":state["file"]=body.split(b"\r\n\r\n",1)[1].split(b"\r\n--",1)[0];return 201,b"",{}
                return 200,state["file"],{}
            if method=="PATCH":state["name"]=json.loads(body)["name"]
            return 200,json.dumps({"id":"item-a","name":state["name"]}).encode(),{}
        users=(("owner-a","a"),("owner-b","b"))
        self.assertEqual(r.smoke(b,fixture,users)["smoke_state"],"passed")
        def unauthenticated(url,method,head,body):
            if head.get("Authorization")=="Bearer owner-b":
                return 401,b"",{}
            return fixture(url,method,head,body)
        with self.assertRaises(r.Denied):r.smoke(b,unauthenticated,users)
        def vulnerable(url,method,head,body):
            if head.get("Authorization")=="Bearer owner-b" and method=="GET" and url.endswith("/item-a"):
                return 200,b'{}',{}
            return fixture(url,method,head,body)
        with self.assertRaises(r.Denied):r.smoke(b,vulnerable,users)

if __name__=="__main__":unittest.main()
