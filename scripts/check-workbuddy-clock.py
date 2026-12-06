"""Exercise the gateway at the plan's Unix timestamps without changing wall time.

Go's build overlay substitutes only clock reads. Authorization, parsing, retry
budgets, HTTP transport, response writing and admission run their real code.
"""
import json
import os
from pathlib import Path
import subprocess
import tempfile

root = Path(__file__).resolve().parents[1] / "backend"
edits = {
    "workbuddy/client.go": ("providerhttp.RetryAt(resp.Header, time.Now())", "providerhttp.RetryAt(resp.Header, fixtureNow())", 2),
    "storage/pool.go": ("return time.Now()", "return fixtureNow()", 1),
    "server/workbuddy_recovery.go": ("upstream.RetryAt <= time.Now().Unix()", "upstream.RetryAt <= fixtureNow().Unix()", 1),
    "server/server.go": ("until - time.Now().Unix()", "until - fixtureNow().Unix()", 1),
    "server/account_retry.go": ("now := time.Now().Unix()", "now := fixtureNow().Unix()", 1),
}
with tempfile.TemporaryDirectory(prefix="workbuddy-clock-") as temp:
    temp = Path(temp)
    overlay = {}
    for file, (old,new,n) in edits.items():
        src = root / "internal" / file
        text = src.read_text()
        if text.count(old) != n:
            raise ValueError(f"Review clock injection for {file}")
        target = temp / file.replace("/", "-")
        target.write_text(text.replace(old,new))
        overlay[str(src)] = str(target)
    for pkg in ("workbuddy", "storage", "server"):
        target = temp / (pkg+"-now.go")
        target.write_text("package "+pkg+"""
import ("os"; "strconv"; "time")
func fixtureNow() time.Time {
 n, err := strconv.ParseInt(os.Getenv("WB_CLOCK_NANOS"),10,64)
 if err != nil { panic(err) }
 return time.Unix(0,n)
}
""")
        overlay[str(root/"internal"/pkg/"fixture_clock.go")] = str(target)
    spec = temp / "overlay.json"
    spec.write_text(json.dumps({"Replace":overlay}))
    subprocess.run([os.getenv("CODEARTS_GO_BIN","go"),"test","-overlay",str(spec),"-tags","wbclock","./internal/server","-run","^TestWorkBuddyClockHTTP$","-count=1","-v"],cwd=root,check=True)
