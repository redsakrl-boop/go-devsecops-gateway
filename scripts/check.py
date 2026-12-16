import os,time,json,base64,hmac,urllib.request as http,urllib.error
def enc(b):
 return base64.urlsafe_b64encode(b).rstrip(b'=')
p=enc(b'{"alg":"HS256","typ":"JWT"}')+b'.'+enc(json.dumps(dict(sub="client",iss="lab",aud="gateway",exp=int(time.time())+60)).encode())
token=(p+b'.'+enc(hmac.digest(os.environ['JWT_KEY'].encode(),p,'sha256'))).decode()
for path,data,code,value in [('catalog',None,200,'book'),('orders',b'{"sku":"book","quantity":2}',201,'240'),('metrics',None,200,'requests_total')]:
 req=http.Request(os.getenv("BASE","http://127.0.0.1:18080")+"/"+path,data,{"Authorization":"Bearer "+token,"Content-Type":"application/json"})
 with http.build_opener(http.ProxyHandler({})).open(req,timeout=5) as r:
  body=r.read().decode()
  print(path,r.status,body)
  if r.status!=code or value not in body:raise ValueError(path)
if os.getenv('BASE'):
 for i in range(110):
  try:
   http.build_opener(http.ProxyHandler({})).open(os.environ['BASE']+'/catalog',timeout=3)
   raise ValueError('missing authentication')
  except urllib.error.HTTPError as e:
   if not i: print('GET /catalog anonymous',e.code)
   if i and e.code==429 and e.headers.get('Retry-After')=='1':
    print('GET /catalog 429 Retry-After 1')
    break
   if e.code!=401: raise
 else: raise ValueError('rate limit')
