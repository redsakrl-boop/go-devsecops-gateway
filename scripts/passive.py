"""Drive the disposable gateway through the loopback ZAP proxy."""
import base64, hmac, http.client, json, os, re, subprocess, time
from pathlib import Path
from urllib.request import build_opener, ProxyHandler

out = Path('/zap/wrk')
proxy = 'http://127.0.0.1:8090/'
target = 'http://gateway:8080'
def api(path):
    with build_opener(ProxyHandler({})).open(proxy+path,timeout=10) as r:
        return r.read()
def enc(data):
    return base64.urlsafe_b64encode(data).rstrip(b'=')
def run():
    for _ in range(90):
        try:
            print(api('JSON/core/view/version/').decode())
            break
        except OSError:
            time.sleep(1)
    else:
        raise RuntimeError('ZAP startup')
    key=os.environ['JWT_KEY'].encode()
    payload=enc(b'{"alg":"HS256","typ":"JWT"}')+b'.'+enc(json.dumps(dict(sub='client',iss='lab',aud='gateway',exp=int(time.time())+60)).encode())
    jwt=payload+b'.'+enc(hmac.digest(key,payload,'sha256'))
    rows=[]
    for path,auth,status in [('health',False,200),('catalog',False,401),('orders',False,401),('catalog',True,200),('orders',True,201)]:
        method='POST' if path=='orders' else 'GET'
        headers={'Content-Type':'application/json'}
        if auth: headers['Authorization']='Bearer '+jwt.decode()
        c=http.client.HTTPConnection('127.0.0.1',8090,timeout=10)
        c.request(method,target+'/'+path,b'{"sku":"book","quantity":2}' if method=='POST' else None,headers)
        r=c.getresponse()
        r.read()
        row=dict(method=method,path='/'+path,authenticated=auth,status=r.status,cache=r.getheader('Cache-Control'),nosniff=r.getheader('X-Content-Type-Options'))
        print(row,flush=True)
        if r.status!=status or 'no-store' not in (row['cache'] or '') or 'nosniff' not in (row['nosniff'] or ''):
            raise RuntimeError(path)
        rows.append(row)
        c.close()
    time.sleep(3)
    for _ in range(90):
        if int(json.loads(api('JSON/pscan/view/recordsToScan/'))['recordsToScan'])==0: break
        time.sleep(1)
    else: raise RuntimeError('passive scan timeout')
    urls=json.loads(api('JSON/core/view/urls/'))['urls']
    if not all(target+r['path'] in urls for r in rows): raise RuntimeError('missing ZAP history')
    (out/'routes.json').write_text(json.dumps(rows,indent=2))
    for ext in ['json','xml','html']:
        report=api('OTHER/core/other/'+ext+'report/')
        if jwt in report or key in report or re.search(rb'eyJ[\w-]+\.eyJ',report): raise RuntimeError('sensitive report')
        (out/('zap.'+ext)).write_bytes(report)
p=subprocess.Popen(['/zap/zap.sh','-daemon','-host','127.0.0.1','-port','8090','-config','api.disablekey=true','-silent'],stdout=subprocess.DEVNULL,stderr=subprocess.STDOUT)
try: run()
finally:
    p.terminate()
