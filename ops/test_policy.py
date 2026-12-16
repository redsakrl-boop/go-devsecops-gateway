from release import api,eligible
ok=api('actions/runs/49372124044')
bad=api('actions/runs/49371076947')
for r,result in [(ok,True),(bad,False),(dict(ok,event='pull_request'),False),(dict(ok,head_branch='lab-validation'),False)]:
    accepted=eligible(r,r['head_sha'])
    print(r['id'],r['event'],r['head_branch'],r['conclusion'],accepted)
    if accepted!=result: raise ValueError()
