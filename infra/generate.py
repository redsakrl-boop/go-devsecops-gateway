import yaml
from pathlib import Path
ns='gateway-lab'
objs=[]
def add(kind,name,**kw):
 api=dict(Deployment='apps/v1',NetworkPolicy='networking.k8s.io/v1').get(kind,'v1')
 obj=dict(apiVersion=api,kind=kind,metadata=dict(name=name,namespace=ns),**kw)
 if kind=='Namespace':del obj['metadata']['namespace']
 objs.append(obj)
add('Namespace',ns)
objs[-1]['metadata']['labels']={'pod-security.kubernetes.io/enforce':'restricted'}
add('ServiceAccount','workload',automountServiceAccountToken=False)
def sel(x):return dict(matchLabels=dict(app=x))
def peer(x):return dict(podSelector=sel(x))
add('NetworkPolicy','default-deny',spec=dict(podSelector={},policyTypes=['Ingress','Egress']))
for role in ['catalog','orders','gateway']:
 labels=dict(app=role)
 probe=lambda path:dict(httpGet=dict(path=path,port=8080),periodSeconds=5)
 container=dict(name=role,image='lab/gateway:local',imagePullPolicy='Never',
 env=[dict(name='ROLE',value=role)],ports=[dict(containerPort=8080)],
 securityContext=dict(allowPrivilegeEscalation=False,readOnlyRootFilesystem=True,capabilities=dict(drop=['ALL'])),
 resources=dict(requests=dict(cpu='20m',memory='24Mi'),limits=dict(cpu='250m',memory='96Mi')),
 readinessProbe=probe('/ready'),livenessProbe=probe('/health'))
 if role=='gateway':
  container['env'].append(dict(name='JWT_KEY',valueFrom=dict(secretKeyRef=dict(name='auth',key='key'))))
 pod=dict(serviceAccountName='workload',automountServiceAccountToken=False,securityContext=dict(runAsNonRoot=True,runAsUser=65532,runAsGroup=65532,seccompProfile=dict(type='RuntimeDefault')),containers=[container])
 add('Deployment',role,spec=dict(replicas=1,selector=sel(role),template=dict(metadata=dict(labels=labels),spec=pod)))
 add('Service',role,spec=dict(selector=labels,ports=[dict(port=8080,targetPort=8080)]))
 if role!='gateway':add('NetworkPolicy',role,spec=dict(podSelector=sel(role),policyTypes=['Ingress'],ingress=[{'from':[peer('gateway')],'ports':[dict(port=8080)]}]))
dns=dict(namespaceSelector=dict(matchLabels={'kubernetes.io/metadata.name':'kube-system'}),podSelector=dict(matchLabels={'k8s-app':'kube-dns'}))
add('NetworkPolicy','gateway',spec=dict(podSelector=sel('gateway'),policyTypes=['Egress'],egress=[dict(to=[peer('catalog'),peer('orders')],ports=[dict(port=8080)]),dict(to=[dns],ports=[dict(port=53,protocol=p) for p in ['UDP','TCP']])]))
Path('infra/app/resources.yaml').write_text(yaml.safe_dump_all(objs,sort_keys=False))
