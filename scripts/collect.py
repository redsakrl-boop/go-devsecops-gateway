"""Pull security artifacts to an isolated local directory, including failed runs."""
import json
from pathlib import Path
import subprocess
import sys
repo="redsakrl-boop/go-devsecops-gateway"
run=sys.argv[1]
if not run.isdecimal():
    raise SystemExit("Expected run ID")
def gh(*args):
    return subprocess.check_output(["gh",*args],text=True)
meta=json.loads(gh("api",f"repos/{repo}/actions/runs/{run}"))
if (meta['path']!='.github/workflows/security.yml' or meta['event']!='push'
    or meta['head_branch']!='main' or meta['status']!='completed'):
    raise SystemExit("Expected completed main push")
target=Path(sys.argv[2])/run
target.mkdir(parents=True,exist_ok=False)
gh("run","download",run,"-R",repo,"-n","security-reports","-D",str(target))
print(meta['head_sha'],meta['conclusion'],target)
