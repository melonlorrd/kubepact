def labels($name):
  {"app.kubernetes.io/name":$name, "app.kubernetes.io/instance":"app"};
def component($name):
  {"app.kubernetes.io/component":$name};
def busybox:
  {name:"check", image:"docker.io/rancher/mirrored-library-busybox:1.37.0",
   imagePullPolicy:"Never", command:["sleep","3600"]};
def deployment($name; $labels):
  {apiVersion:"apps/v1", kind:"Deployment", metadata:{name:$name}, spec:{
    replicas:1, selector:{matchLabels:$labels},
    template:{metadata:{labels:$labels,annotations:{revision:"one"}},
              spec:{automountServiceAccountToken:false,terminationGracePeriodSeconds:1,containers:[busybox]}}
  }};
def change:
  .spec.template.metadata.annotations.revision="two";
def selector($id; $name; $before; $after):
  deployment($name; $before) as $initial |
  {($id+"0"):$initial, ($id+"1"):deployment($name; $after),
   ($id+"2"):($initial | change | if $id=="os" then .spec.replicas=2 else . end)};
def loki($name; $part; $count):
  deployment("app-"+$name+"-"+$part; labels($name)+component($part)) |
  .kind="StatefulSet" |
  .spec.serviceName=(.metadata.name+"-headless") |
  .spec.replicas=$count | .spec.podManagementPolicy="Parallel" |
  .spec.volumeClaimTemplates=[{metadata:{name:"data"},spec:{accessModes:["ReadWriteOnce"],
    storageClassName:"local-path",resources:{requests:{storage:"8Mi"}}}}] |
  .spec.template.spec.containers[0].volumeMounts=[{name:"data",mountPath:"/var/loki"}];
def storage($part):
  loki("loki-simple-scalable"; $part; 1) as $initial |
  {($part+"0"):$initial, ($part+"1"):(loki("loki"; $part; 3) | change), ($part+"2"):($initial | change)};
def issuer:
  "is-tractusx-issuerservice" as $name |
  {apiVersion:"v1",kind:"ConfigMap",metadata:{name:($name+"-config")},
   data:{"edc.vault.hashicorp.timeout.seconds":"30"}} as $old |
  ($old | .data["edc.vault.hashicorp.timeout.seconds"]="31") as $new |
  (deployment($name; {"app.kubernetes.io/name":"tractusx-issuerservice","app.kubernetes.io/instance":"is"}) |
   .spec.template.spec.containers[0].envFrom=[{configMapRef:$old.metadata}]) as $pod |
  {cm0:$old,cm1:$new,cm2:$new,tx0:$pod,tx1:$pod,tx2:($pod|change)};
def tempo:
  "app-tempo-querier" as $name |
  (labels("tempo")+component("querier")) as $labels |
  def service($port; $target):
    {apiVersion:"v1",kind:"Service",metadata:{name:$name},spec:{selector:$labels,
      ports:[{name:"http-metrics",port:$port,targetPort:$target,protocol:"TCP"}]}};
  def listener($port; $body):
    deployment($name; $labels) | .spec.template.spec.containers[0] += {
      command:["sh","-ec","echo \($body) >/tmp/index.html && exec httpd -f -p \($port) -h /tmp"],
      ports:[{name:"http-metrics",containerPort:$port}],
      readinessProbe:{httpGet:{path:"/",port:"http-metrics"},periodSeconds:1}};
  {"pod-old":listener(3100;"old"),"pod-new":listener(3200;"new"),
   "service-old":service(3100;3100),"service-named":service(3100;"http-metrics"),
   "service-new":service(3200;"http-metrics")};

"opensearch-dashboards" as $os |
{app:"app-metricbeat-metrics",release:"app"} as $metric |
selector("os"; $os; {app:$os,release:$os}; {"app.kubernetes.io/name":$os,"app.kubernetes.io/instance":$os}) +
selector("argo"; "app-argo-rollouts"; labels("argo-rollouts"); labels("argo-rollouts")+component("rollouts-controller")) +
selector("jira"; "app-jiralert"; labels("app"); labels("jiralert")) +
selector("ksm"; "app-kube-state-metrics"; {"app.kubernetes.io/name":"kube-state-metrics"}; {app:"kube-state-metrics"}) +
selector("metric"; "app-metricbeat-metrics"; $metric; $metric+{chart:"metricbeat-7.3.0",heritage:"Helm"}) +
storage("read") + storage("write") + issuer + tempo
