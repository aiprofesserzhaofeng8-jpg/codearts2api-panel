"""Read synthetic policy snapshots with the unmodified schema-17 storage package."""
import json
import io
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile

root = Path(__file__).resolve().parents[1]
baseline = "a419e3e"
go = os.environ.get("CODEARTS_GO_BIN", "go")
with tempfile.TemporaryDirectory(prefix="declared-schema17-") as tmp:
    folder = Path(tmp)
    archive = subprocess.check_output(["git", "archive", baseline, "backend"], cwd=root)
    with tarfile.open(fileobj=io.BytesIO(archive)) as tar:
        tar.extractall(folder, filter="data")
    # Start with a current binary's synthetic full policy, then vary only the
    # policy record. The fourth case is an intentionally invalid control.
    writer = folder / "write_test.go"
    writer.write_text('''package storage
import ("os";"testing";"codearts2api/internal/config")
func TestDeclaredFixture(t *testing.T){
 s,e:=Open(os.Getenv("DECLARED_FIXTURE"));if e!=nil{t.Fatal(e)}
 p:=config.DefaultModelPolicies()["trae/cn/deepseek-v4.1-flash"]
 p.DeclaredEffortLevels="low,medium,high";p.DateDeclaration()
 if e=s.SetModelPolicyAndSave("trae/cn/minimax-m4",p);e!=nil{t.Fatal(e)}
}
''')
    overlay = folder / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(root / "backend/internal/storage/declared_fixture_test.go"):str(writer)}}))
    fixture = folder / "raw.json"
    env = {**os.environ, "DECLARED_FIXTURE":str(fixture)}
    subprocess.run([go,"test","-overlay",str(overlay),"./internal/storage","-run","^TestDeclaredFixture$","-count=1"],cwd=root/"backend",env=env,check=True)
    snapshot = json.loads(fixture.read_text())
    uid = "um_0123456789abcdef0123456789abcdef"
    raw = "trae/cn/minimax-m4"
    full = snapshot["model_policies"][raw]
    assert full["declared_effort_levels"] == ["low","medium","high"]
    snapshot["unified_models"] = [dict(id=uid,name="minimax-m4",enabled=True,revision=1,sources=[dict(id=raw,enabled=True)])]
    for case, policy in [("full",full), ("validated",dict(inherit_limits=True,reasoning_policy=dict(mode="validated"))), ("legacy",dict(inherit_limits=True,reasoning_policy=dict(mode="legacy"),declared_effort_levels=["high"]))]:
        snapshot["model_policies"]["unified/"+uid] = policy
        (folder/(case+".json")).write_text(json.dumps(snapshot))
    reader = folder/"backend/internal/storage/declared_fixture_test.go"
    reader.write_text('''package storage
import ("os";"path/filepath";"testing";"strings")
func TestOldOpenDeclared(t *testing.T){
 for _,name:=range []string{"raw","full","validated","legacy"}{t.Run(name,func(t *testing.T){
 _,err:=Open(filepath.Join(filepath.Dir(os.Getenv("DECLARED_FIXTURE")),name+".json"))
 if name=="legacy"{if err==nil || !strings.Contains(err.Error(),"统一策略引用或字段无效"){t.Fatal(err)}}else if err!=nil{t.Fatal(err)}
 })}
}
''')
    subprocess.run([go,"test","./internal/storage","-run","^TestOldOpenDeclared$","-count=1","-v"],cwd=folder/"backend",env=env,check=True)
