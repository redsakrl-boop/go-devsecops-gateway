import json,sys,pathlib
def failure(kind,value,tb):
 print(json.dumps(dict(passed=False,error=kind.__name__,reason=str(value)[:180])))
sys.excepthook=failure
root=pathlib.Path(sys.argv[1])
block=[]
reviewed=[]
def load(name):
 data=json.loads((root/name).read_text())
 if not isinstance(data,dict):raise ValueError(name)
 return data
for name in ('iac','image'):
 report=load(name+'.json')
 results=report['Results']
 if not results or report['SchemaVersion']!=2:raise ValueError(name)
 if name=='image' and not any(r.get('Type')=='gobinary' for r in results):raise ValueError('missing Go binary')
 if name=='iac' and not any(r.get('MisconfSummary',{}).get('Successes',0)>0 for r in results):raise ValueError('no checks')
 for result in results:
  for key in ('Misconfigurations','Vulnerabilities'):
   for issue in result.get(key,[]):
    if issue['Severity'] in ('HIGH','CRITICAL','UNKNOWN'):block.append(issue.get('ID') or issue['VulnerabilityID'])
if sys.argv[2:]!=['--trivy-only']:
 deps=load('dependency-check-report.json')['dependencies']
 if not deps:raise ValueError('empty SCA')
 for dep in deps:
  for v in dep.get('vulnerabilities',[]):
   # The CVE product references point to lcobucci/jwt (PHP), not the Go module.
   # Preserve the raw finding. Re-evaluate on a package or advisory change.
   if (v['name']=='CVE-2025-45770' and
       [p['id'] for p in dep.get('packages',[])]==['pkg:golang/github.com/golang-jwt/jwt/v5@5.4.0'] and
       any(ref.get('url')=='https://github.com/lcobucci/jwt' for ref in v.get('references',[])) and
       dep.get('vulnerabilityIds')==[{'id':'cpe:2.3:a:jwt_project:jwt:5.4.0:*:*:*:*:*:*:*','confidence':'LOW'}]):
    reviewed.append(dict(id=v['name'],reason='CVE refers to lcobucci/jwt (PHP)',package=dep['packages'][0]['id']))
    continue
   if v.get('severity' ,'unknown').upper() not in ('LOW','MEDIUM','MODERATE'):block.append(v['name'])
 runs=load('go.sarif')['runs']
 if not runs:raise ValueError('empty CodeQL')
 for run in runs:
  if run['tool']['driver']['name']!='CodeQL':raise ValueError('scanner')
  block.extend(r['ruleId'] for r in run['results'])
 sites=load('zap.json')['site']
 if not sites:raise ValueError('empty DAST')
 for site in sites:
  block.extend(a['name'] for a in site['alerts'] if int(a['riskcode'])>=3)
print(json.dumps(dict(scope=sys.argv[2:] or ['all'],blocked=block,reviewed=reviewed,passed=not block)))
sys.exit(bool(block))
