"""One pull cycle. Only the installed root-owned copy can deploy."""
import fcntl, hashlib, io, json, os, re, subprocess as sp, sys, tarfile, zipfile
from pathlib import Path
from urllib.request import build_opener, ProxyHandler

repo = 'redsakrl-boop/go-devsecops-gateway'
base = 'repos/'+repo+'/'
roles = ('catalog','orders','gateway')
here = Path(__file__).resolve().parent
def check(ok, reason):
    if not ok:
        raise ValueError(reason)

def api(path):
    with build_opener(ProxyHandler({})).open('https://api.github.com/'+base+path,timeout=25) as r:
        return json.load(r)

def eligible(r,sha):
    return (r['event']=='push' and r['head_branch']=='main' and r['head_sha']==sha
            and r['repository']['full_name']==r['head_repository']['full_name']==repo
            and r['workflow_id']==454098211 and r['path']=='.github/workflows/security.yml'
            and r['status']=='completed' and r['conclusion']=='success')

def archive(a,sha):
    cmd=['/usr/bin/gh','api',base+'actions/artifacts/'+str(int(a['id']))+'/zip']
    if os.getuid()==0:
        cmd=['/usr/sbin/runuser','-u','vboxuser','--','/usr/bin/env','-i',
             'HOME=/home/vboxuser','PATH=/usr/bin:/bin','DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus']+cmd
    raw=sp.check_output(cmd,timeout=90)
    check('sha256:'+hashlib.sha256(raw).hexdigest()==a['digest'],'GitHub digest')
    with zipfile.ZipFile(io.BytesIO(raw)) as z:
        check(sorted(z.namelist())==['app.tar','app.tar.sha256'] and sum(i.file_size for i in z.infolist())<64000000,'zip')
        data=z.read('app.tar')
        digest=hashlib.sha256(data).hexdigest()
        check(z.read('app.tar.sha256').decode().strip()==digest+'  app.tar','checksum')
    with tarfile.open(fileobj=io.BytesIO(data),mode='r:') as t:
        check(t.getnames().count('manifest.json')==1,'manifest')
        m=json.load(t.extractfile('manifest.json'))
        check(len(m)==1 and m[0]['RepoTags']==['lab/gateway:'+sha],'tag')
    print('verified',a['digest'],digest,sha,flush=True)
    return data

def k(*args):
    return sp.check_output(['/usr/local/bin/k3s','kubectl','-n','gateway-lab',*args],text=True).strip()

def images():
    return [k('get','deploy/'+r,'-o','jsonpath={.spec.template.spec.containers[0].image}') for r in roles]

def rollout(tag):
    for r in roles:
        print(k('set','image','deployment/'+r,r+'=lab/gateway:'+tag))
    for r in roles:
        print(k('rollout','status','deployment/'+r,'--timeout=120s'))
    check(images()==['lab/gateway:'+tag]*3,'rollout')
    print(k('get','pods','-o','wide'),flush=True)
    sp.run(['/bin/bash',str(here/'verify')],check=True,cwd=here)

def main():
    live=os.getuid()==0
    state=Path('/var/lib/v24-release')
    if live:
        check(here==Path('/usr/local/lib/v24-release'),'install first')
        lock=(state/'lock').open('a')
        fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
        if sys.argv[1:]==['rollback-test']:
            old,new=(state/'pair').read_text().split()
            check(old!=new and images()==['lab/gateway:'+new]*3,'revision')
            try: rollout(old)
            finally: rollout(new)
            return
    sha=api('commits/main')['sha']
    check(re.fullmatch('[a-f0-9]{40}',sha),'sha')
    r=api('actions/workflows/454098211/runs?branch=main&event=push&per_page=1')['workflow_runs'][0]
    print(r['id'],sha,r['status'],r['conclusion'],flush=True)
    if not eligible(r,sha):
        print('skip unapproved')
        return
    if live:
        before=images()
        print('before',before,flush=True)
        if before==['lab/gateway:'+sha]*3:
            print('unchanged')
            return
        check(len(set(before))==1 and re.fullmatch('lab/gateway:[0-9a-f]{40}',before[0]),'mixed revision')
        old=before[0].split(':')[1]
        check(old=='9a7297a61b072db254a2df2268569da0d70b0c3e' or
              (state/'pair').read_text().split()[-1]==old,'unknown predecessor')
    a,=[a for a in api('actions/runs/%d/artifacts'%r['id'])['artifacts']
        if a['name']=='approved-'+sha and not a['expired'] and a['workflow_run']['head_sha']==sha]
    data=archive(a,sha)
    if not live: return
    check(api('commits/main')['sha']==sha and eligible(api('actions/runs/%d'%r['id']),sha),'stale')
    sp.run(['/usr/local/bin/k3s','ctr','-n','k8s.io','images','import','-'],input=data,check=True)
    try: rollout(sha)
    except Exception:
        rollout(old)
        raise
    (state/'pair').write_text(old+' '+sha+'\n')
if __name__=='__main__': main()
